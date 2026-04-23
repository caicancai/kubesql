package k8s

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/caicancai/kubernetes-sql-engine/internal/catalog"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/caicancai/kubernetes-sql-engine/internal/sql"
)

// ResultSet holds the tabular result of executing a SELECT.
type ResultSet struct {
	Columns []string
	Rows    [][]string
}

// Executor runs parsed SELECT statements against the cluster.
type Executor struct {
	client  kubernetes.Interface
	catalog *catalog.Catalog
}

func NewExecutor(client kubernetes.Interface) *Executor {
	return NewExecutorWithCatalog(client, catalog.New())
}

func NewExecutorWithCatalog(client kubernetes.Interface, cat *catalog.Catalog) *Executor {
	return &Executor{client: client, catalog: cat}
}

// Execute runs stmt and returns the result set.
func (e *Executor) Execute(ctx context.Context, stmt sql.Statement) (*ResultSet, error) {
	switch s := stmt.(type) {
	case *sql.SelectStmt:
		return e.executeSelect(ctx, s)
	case *sql.CreateTableStmt:
		return e.executeCreate(ctx, s)
	default:
		return nil, fmt.Errorf("unsupported statement")
	}
}

func (e *Executor) executeCreate(ctx context.Context, stmt *sql.CreateTableStmt) (*ResultSet, error) {
	if strings.EqualFold(stmt.Settings["resource"], "pod") {
		return e.executeCreatePod(ctx, stmt)
	}
	spec, err := e.catalog.RegisterCreate(stmt)
	if err != nil {
		return nil, err
	}
	return &ResultSet{
		Columns: []string{"status", "table", "resource"},
		Rows:    [][]string{{"registered", spec.Name, spec.Resource}},
	}, nil
}

func (e *Executor) executeCreatePod(ctx context.Context, stmt *sql.CreateTableStmt) (*ResultSet, error) {
	namespace := stmt.Settings["namespace"]
	if namespace == "" {
		namespace = "default"
	}
	values := createValues(stmt.Columns)
	image := values["image"]
	if image == "" {
		return nil, fmt.Errorf("CREATE TABLE %s requires image VALUE when resource='pod'", stmt.Name)
	}

	container := corev1.Container{
		Name:  stmt.Name,
		Image: image,
	}
	if portText := values["port"]; portText != "" {
		port, err := strconv.Atoi(portText)
		if err != nil {
			return nil, fmt.Errorf("invalid port %q: %w", portText, err)
		}
		container.Ports = []corev1.ContainerPort{{ContainerPort: int32(port)}}
	}
	if envText := values["env"]; envText != "" {
		container.Env = parseEnv(envText)
	}
	resources := corev1.ResourceList{}
	if cpu := values["cpu"]; cpu != "" {
		qty, err := resource.ParseQuantity(cpu)
		if err != nil {
			return nil, fmt.Errorf("invalid cpu %q: %w", cpu, err)
		}
		resources[corev1.ResourceCPU] = qty
	}
	if memory := values["memory"]; memory != "" {
		qty, err := resource.ParseQuantity(memory)
		if err != nil {
			return nil, fmt.Errorf("invalid memory %q: %w", memory, err)
		}
		resources[corev1.ResourceMemory] = qty
	}
	if len(resources) > 0 {
		container.Resources.Requests = resources
	}

	restartPolicy := corev1.RestartPolicyAlways
	if value := stmt.Settings["restart_policy"]; value != "" {
		restartPolicy = corev1.RestartPolicy(value)
	}
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:        stmt.Name,
			Namespace:   namespace,
			Labels:      parseKeyValueList(stmt.Settings["labels"]),
			Annotations: parseKeyValueList(stmt.Settings["annotations"]),
		},
		Spec: corev1.PodSpec{
			RestartPolicy: restartPolicy,
			Containers:    []corev1.Container{container},
		},
	}
	if _, err := e.client.CoreV1().Pods(namespace).Create(ctx, pod, metav1.CreateOptions{}); err != nil {
		return nil, fmt.Errorf("create pod %q in namespace %q: %w", stmt.Name, namespace, err)
	}
	return &ResultSet{
		Columns: []string{"status", "namespace", "pod", "image"},
		Rows:    [][]string{{"created", namespace, stmt.Name, image}},
	}, nil
}

func (e *Executor) executeSelect(ctx context.Context, stmt *sql.SelectStmt) (*ResultSet, error) {
	if table, ok := e.catalog.Resolve(stmt.From); ok {
		return e.executeCatalogSelect(ctx, stmt, table)
	}
	return e.executeNamespaceSelect(ctx, stmt)
}

func (e *Executor) executeNamespaceSelect(ctx context.Context, stmt *sql.SelectStmt) (*ResultSet, error) {
	pods, err := e.client.CoreV1().Pods(stmt.From).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list pods in namespace %q: %w", stmt.From, err)
	}

	cols := defaultColumns
	if !stmt.IsStar() {
		cols = stmt.Columns
	}

	if err := validateColumns(cols); err != nil {
		return nil, err
	}

	if stmt.Where != nil {
		if err := validateWhereColumns(stmt.Where); err != nil {
			return nil, err
		}
	}

	rows := make([][]string, 0, len(pods.Items))
	for i := range pods.Items {
		pod := &pods.Items[i]
		if stmt.Where != nil {
			match, err := evalPredicate(stmt.Where, func(col string) (string, bool) {
				return namespacePodField(pod, col)
			})
			if err != nil {
				return nil, err
			}
			if !match {
				continue
			}
		}
		rows = append(rows, projectPod(pod, cols))
	}

	return &ResultSet{Columns: cols, Rows: rows}, nil
}

func (e *Executor) executeCatalogSelect(ctx context.Context, stmt *sql.SelectStmt, table catalog.TableSpec) (*ResultSet, error) {
	if !strings.EqualFold(table.Resource, "pods") {
		return nil, fmt.Errorf("unsupported resource for table %q: %s", table.Name, table.Resource)
	}

	namespace := ""
	if table.NamespaceScoped {
		namespace, _ = eqString(stmt.Where, "namespace")
	}
	pods, err := e.client.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list pods for table %q: %w", table.Name, err)
	}

	cols := table.ColumnNames()
	if !stmt.IsStar() {
		cols = stmt.Columns
	}
	if err := validateCatalogColumns(table, cols); err != nil {
		return nil, err
	}
	if stmt.Where != nil {
		if err := validateCatalogWhereColumns(table, stmt.Where); err != nil {
			return nil, err
		}
	}

	rows := make([][]string, 0, len(pods.Items))
	for i := range pods.Items {
		pod := &pods.Items[i]
		if stmt.Where != nil {
			match, err := evalPredicate(stmt.Where, func(col string) (string, bool) {
				return catalogPodField(table, pod, col)
			})
			if err != nil {
				return nil, err
			}
			if !match {
				continue
			}
		}
		row, err := projectCatalogPod(table, pod, cols)
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return &ResultSet{Columns: cols, Rows: rows}, nil
}

// evalPredicate evaluates an Expr against a Pod and returns whether the row
// satisfies the predicate. Residual filter only — we do not yet push predicates
// down to k8s LabelSelector / FieldSelector.
func evalPredicate(expr sql.Expr, valueOf func(string) (string, bool)) (bool, error) {
	be, ok := expr.(*sql.BinaryExpr)
	if !ok {
		return false, fmt.Errorf("unsupported expression in WHERE")
	}
	if be.Op != sql.OpEq {
		return false, fmt.Errorf("only '=' is supported in WHERE")
	}
	col, ok := be.L.(*sql.ColumnRef)
	if !ok {
		return false, fmt.Errorf("left side of '=' must be a column name")
	}
	lit, ok := be.R.(*sql.StringLit)
	if !ok {
		return false, fmt.Errorf("right side of '=' must be a string literal")
	}
	value, ok := valueOf(col.Name)
	if !ok {
		return false, fmt.Errorf("unknown column in WHERE: %q", col.Name)
	}
	return value == lit.Value, nil
}

func validateWhereColumns(expr sql.Expr) error {
	be, ok := expr.(*sql.BinaryExpr)
	if !ok {
		return nil
	}
	if col, ok := be.L.(*sql.ColumnRef); ok {
		if _, known := knownColumns[strings.ToLower(col.Name)]; !known {
			return fmt.Errorf("unknown column in WHERE: %q", col.Name)
		}
	}
	return nil
}

func validateCatalogWhereColumns(table catalog.TableSpec, expr sql.Expr) error {
	be, ok := expr.(*sql.BinaryExpr)
	if !ok {
		return nil
	}
	if col, ok := be.L.(*sql.ColumnRef); ok {
		if _, known := table.Column(col.Name); !known {
			return fmt.Errorf("unknown column in WHERE: %q", col.Name)
		}
	}
	return nil
}

// --- column catalog ---

// defaultColumns is what "SELECT *" expands to.
// Kept close to `kubectl get pods` so users can correlate output.
var defaultColumns = []string{"name", "ready", "status", "restarts", "age", "ip", "node"}

var knownColumns = map[string]struct{}{
	"name": {}, "namespace": {}, "ready": {}, "status": {}, "restarts": {},
	"age": {}, "ip": {}, "node": {}, "created_at": {},
}

func validateColumns(cols []string) error {
	for _, c := range cols {
		if _, ok := knownColumns[strings.ToLower(c)]; !ok {
			return fmt.Errorf("unknown column: %q", c)
		}
	}
	return nil
}

func projectPod(p *corev1.Pod, cols []string) []string {
	out := make([]string, len(cols))
	for i, c := range cols {
		out[i] = podField(p, strings.ToLower(c))
	}
	return out
}

func namespacePodField(p *corev1.Pod, col string) (string, bool) {
	name := strings.ToLower(col)
	if _, ok := knownColumns[name]; !ok {
		return "", false
	}
	return podField(p, name), true
}

func validateCatalogColumns(table catalog.TableSpec, cols []string) error {
	for _, c := range cols {
		if _, ok := table.Column(c); !ok {
			return fmt.Errorf("unknown column: %q", c)
		}
	}
	return nil
}

func projectCatalogPod(table catalog.TableSpec, p *corev1.Pod, cols []string) ([]string, error) {
	out := make([]string, len(cols))
	for i, c := range cols {
		value, ok := catalogPodField(table, p, c)
		if !ok {
			return nil, fmt.Errorf("unknown column: %q", c)
		}
		out[i] = value
	}
	return out, nil
}

func catalogPodField(table catalog.TableSpec, p *corev1.Pod, col string) (string, bool) {
	spec, ok := table.Column(col)
	if !ok {
		return "", false
	}
	return podFieldPath(p, spec.FieldPath), true
}

func podFieldPath(p *corev1.Pod, path []string) string {
	key := strings.Join(path, ".")
	switch key {
	case "metadata.name":
		return p.Name
	case "metadata.namespace":
		return p.Namespace
	case "metadata.creationTimestamp":
		if p.CreationTimestamp.IsZero() {
			return ""
		}
		return p.CreationTimestamp.UTC().Format(time.RFC3339)
	case "metadata.labels":
		return formatStringMap(p.Labels)
	case "metadata.annotations":
		return formatStringMap(p.Annotations)
	case "status.phase":
		return string(p.Status.Phase)
	case "status.podIP":
		return p.Status.PodIP
	case "spec.nodeName":
		return p.Spec.NodeName
	}
	if len(path) == 3 && path[0] == "metadata" && path[1] == "labels" {
		return p.Labels[path[2]]
	}
	if len(path) == 3 && path[0] == "metadata" && path[1] == "annotations" {
		return p.Annotations[path[2]]
	}
	return ""
}

func createValues(columns []sql.ColumnDef) map[string]string {
	values := make(map[string]string, len(columns))
	for _, col := range columns {
		if col.Value != "" {
			values[strings.ToLower(col.Name)] = col.Value
		}
	}
	return values
}

func parseEnv(text string) []corev1.EnvVar {
	values := parseKeyValueList(text)
	env := make([]corev1.EnvVar, 0, len(values))
	for key, value := range values {
		env = append(env, corev1.EnvVar{Name: key, Value: value})
	}
	sort.Slice(env, func(i, j int) bool {
		return env[i].Name < env[j].Name
	})
	return env
}

func parseKeyValueList(text string) map[string]string {
	out := map[string]string{}
	for _, part := range strings.Split(text, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		key, value, ok := strings.Cut(part, "=")
		if !ok {
			out[strings.TrimSpace(part)] = ""
			continue
		}
		out[strings.TrimSpace(key)] = strings.TrimSpace(value)
	}
	return out
}

func podField(p *corev1.Pod, col string) string {
	switch col {
	case "name":
		return p.Name
	case "namespace":
		return p.Namespace
	case "ready":
		ready, total := 0, len(p.Spec.Containers)
		for _, cs := range p.Status.ContainerStatuses {
			if cs.Ready {
				ready++
			}
		}
		return fmt.Sprintf("%d/%d", ready, total)
	case "status":
		return string(p.Status.Phase)
	case "restarts":
		var n int32
		for _, cs := range p.Status.ContainerStatuses {
			n += cs.RestartCount
		}
		return strconv.Itoa(int(n))
	case "age":
		if p.CreationTimestamp.IsZero() {
			return "<unknown>"
		}
		return humanizeAge(time.Since(p.CreationTimestamp.Time))
	case "ip":
		return p.Status.PodIP
	case "node":
		return p.Spec.NodeName
	case "created_at":
		return p.CreationTimestamp.UTC().Format(time.RFC3339)
	}
	return ""
}

func eqString(expr sql.Expr, column string) (string, bool) {
	be, ok := expr.(*sql.BinaryExpr)
	if !ok || be.Op != sql.OpEq {
		return "", false
	}
	col, ok := be.L.(*sql.ColumnRef)
	if !ok || !strings.EqualFold(col.Name, column) {
		return "", false
	}
	lit, ok := be.R.(*sql.StringLit)
	if !ok {
		return "", false
	}
	return lit.Value, true
}

func formatStringMap(values map[string]string) string {
	if len(values) == 0 {
		return ""
	}
	parts := make([]string, 0, len(values))
	for key, value := range values {
		parts = append(parts, key+"="+value)
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

// humanizeAge mimics kubectl's short duration formatting (e.g. "3m12s", "5h", "2d").
func humanizeAge(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm%ds", int(d.Minutes()), int(d.Seconds())%60)
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours())/24)
	}
}
