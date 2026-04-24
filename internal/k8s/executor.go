package k8s

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/caicancai/kubernetes-sql-engine/internal/catalog"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/labels"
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
	bound, err := e.bindStatement(stmt)
	if err != nil {
		return nil, err
	}
	plan, err := e.planStatement(bound)
	if err != nil {
		return nil, err
	}
	return e.executePlan(ctx, plan)
}

func (e *Executor) executeCatalogCreate(stmt *sql.CreateTableStmt) (*ResultSet, error) {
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

func (e *Executor) executeShowTables() *ResultSet {
	tables := e.catalog.List()
	rows := make([][]string, 0, len(tables))
	for _, table := range tables {
		rows = append(rows, []string{
			table.Name,
			table.Resource,
			table.APIVersion,
			strconv.FormatBool(table.NamespaceScoped),
		})
	}
	return &ResultSet{
		Columns: []string{"table", "resource", "api_version", "namespace_scoped"},
		Rows:    rows,
	}
}

func (e *Executor) executeDescribeTable(table catalog.TableSpec) *ResultSet {
	rows := make([][]string, 0, len(table.Columns))
	for _, col := range table.Columns {
		rows = append(rows, []string{
			col.Name,
			col.Type,
			strings.Join(col.FieldPath, "."),
			table.Resource,
		})
	}
	return &ResultSet{
		Columns: []string{"column", "type", "field_path", "resource"},
		Rows:    rows,
	}
}

func (e *Executor) executeNamespaceSelectPlan(ctx context.Context, plan *selectPlan) (*ResultSet, error) {
	pods, err := e.client.CoreV1().Pods(plan.namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list pods in namespace %q: %w", plan.namespace, err)
	}

	rowMaps := make([]map[string]string, 0, len(pods.Items))
	for i := range pods.Items {
		pod := &pods.Items[i]
		if plan.residual != nil {
			match, err := evalPredicate(plan.residual, func(col string) (string, bool) {
				return namespacePodField(pod, col)
			})
			if err != nil {
				return nil, err
			}
			if !match {
				continue
			}
		}
		rowMaps = append(rowMaps, legacyPodRow(pod))
	}

	if err := applyOrderByLegacy(rowMaps, plan.stmt.OrderBy); err != nil {
		return nil, err
	}
	rows := projectRows(rowMaps, plan.columns)
	rows = applyLimit(rows, plan.stmt.Limit)
	return &ResultSet{Columns: plan.columns, Rows: rows}, nil
}

func (e *Executor) executeCatalogSelectPlan(ctx context.Context, plan *selectPlan) (*ResultSet, error) {
	rowMaps, err := e.listCatalogRows(ctx, plan)
	if err != nil {
		return nil, err
	}
	if plan.residual != nil {
		filtered := rowMaps[:0]
		for _, row := range rowMaps {
			match, err := evalPredicate(plan.residual, func(col string) (string, bool) {
				value, ok := row[strings.ToLower(col)]
				return value, ok
			})
			if err != nil {
				return nil, err
			}
			if match {
				filtered = append(filtered, row)
			}
		}
		rowMaps = filtered
	}
	if err := applyOrderByCatalog(*plan.table, rowMaps, plan.stmt.OrderBy); err != nil {
		return nil, err
	}
	rows := projectRows(rowMaps, plan.columns)
	rows = applyLimit(rows, plan.stmt.Limit)
	return &ResultSet{Columns: plan.columns, Rows: rows}, nil
}

// evalPredicate evaluates an Expr against one logical row.
func evalPredicate(expr sql.Expr, valueOf func(string) (string, bool)) (bool, error) {
	switch e := expr.(type) {
	case *sql.BinaryExpr:
		if e.Op != sql.OpEq {
			return false, fmt.Errorf("only '=' is supported in WHERE")
		}
		col, ok := e.L.(*sql.ColumnRef)
		if !ok {
			return false, fmt.Errorf("left side of '=' must be a column name")
		}
		lit, ok := e.R.(*sql.StringLit)
		if !ok {
			return false, fmt.Errorf("right side of '=' must be a string literal")
		}
		value, ok := valueOf(col.Name)
		if !ok {
			return false, fmt.Errorf("unknown column in WHERE: %q", col.Name)
		}
		return value == lit.Value, nil
	case *sql.AndExpr:
		for _, term := range e.Terms {
			match, err := evalPredicate(term, valueOf)
			if err != nil {
				return false, err
			}
			if !match {
				return false, nil
			}
		}
		return true, nil
	default:
		return false, fmt.Errorf("unsupported expression in WHERE")
	}
}

func validateWhereColumns(expr sql.Expr) error {
	return validateExprColumns(expr, func(name string) bool {
		_, known := knownColumns[strings.ToLower(name)]
		return known
	})
}

func validateCatalogWhereColumns(table catalog.TableSpec, expr sql.Expr) error {
	return validateExprColumns(expr, func(name string) bool {
		if base, _, ok := splitMapLookup(name); ok {
			return supportsLabelSelector(table, base)
		}
		_, known := table.Column(name)
		return known
	})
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

func deploymentFieldPath(d *appsv1.Deployment, path []string) string {
	key := strings.Join(path, ".")
	switch key {
	case "metadata.name":
		return d.Name
	case "metadata.namespace":
		return d.Namespace
	case "metadata.creationTimestamp":
		if d.CreationTimestamp.IsZero() {
			return ""
		}
		return d.CreationTimestamp.UTC().Format(time.RFC3339)
	case "spec.replicas":
		if d.Spec.Replicas == nil {
			return "0"
		}
		return strconv.FormatInt(int64(*d.Spec.Replicas), 10)
	case "status.readyReplicas":
		return strconv.FormatInt(int64(d.Status.ReadyReplicas), 10)
	case "status.availableReplicas":
		return strconv.FormatInt(int64(d.Status.AvailableReplicas), 10)
	case "status.updatedReplicas":
		return strconv.FormatInt(int64(d.Status.UpdatedReplicas), 10)
	case "spec.template.spec.containers.images":
		images := make([]string, 0, len(d.Spec.Template.Spec.Containers))
		for _, c := range d.Spec.Template.Spec.Containers {
			images = append(images, c.Image)
		}
		sort.Strings(images)
		return strings.Join(images, ",")
	}
	return ""
}

func serviceFieldPath(svc *corev1.Service, path []string) string {
	key := strings.Join(path, ".")
	switch key {
	case "metadata.name":
		return svc.Name
	case "metadata.namespace":
		return svc.Namespace
	case "metadata.creationTimestamp":
		if svc.CreationTimestamp.IsZero() {
			return ""
		}
		return svc.CreationTimestamp.UTC().Format(time.RFC3339)
	case "spec.type":
		return string(svc.Spec.Type)
	case "spec.clusterIP":
		return svc.Spec.ClusterIP
	case "spec.selector":
		return formatStringMap(svc.Spec.Selector)
	case "spec.ports":
		parts := make([]string, 0, len(svc.Spec.Ports))
		for _, port := range svc.Spec.Ports {
			parts = append(parts, fmt.Sprintf("%d/%s", port.Port, port.Protocol))
		}
		return strings.Join(parts, ",")
	}
	return ""
}

func nodeFieldPath(node *corev1.Node, path []string) string {
	key := strings.Join(path, ".")
	switch key {
	case "metadata.name":
		return node.Name
	case "metadata.creationTimestamp":
		if node.CreationTimestamp.IsZero() {
			return ""
		}
		return node.CreationTimestamp.UTC().Format(time.RFC3339)
	case "status.ready":
		for _, cond := range node.Status.Conditions {
			if cond.Type == corev1.NodeReady {
				if cond.Status == corev1.ConditionTrue {
					return "Ready"
				}
				return "NotReady"
			}
		}
		return "Unknown"
	case "status.addresses.internalIP":
		for _, addr := range node.Status.Addresses {
			if addr.Type == corev1.NodeInternalIP {
				return addr.Address
			}
		}
		return ""
	case "status.nodeInfo.kubeletVersion":
		return node.Status.NodeInfo.KubeletVersion
	case "status.nodeInfo.osImage":
		return node.Status.NodeInfo.OSImage
	}
	return ""
}

func eventFieldPath(event *corev1.Event, path []string) string {
	key := strings.Join(path, ".")
	switch key {
	case "metadata.name":
		return event.Name
	case "metadata.namespace":
		return event.Namespace
	case "reason":
		return event.Reason
	case "type":
		return event.Type
	case "involvedObject.name":
		return event.InvolvedObject.Name
	case "message":
		return event.Message
	case "lastTimestamp":
		if event.LastTimestamp.IsZero() {
			return ""
		}
		return event.LastTimestamp.UTC().Format(time.RFC3339)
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

func legacyPodRow(p *corev1.Pod) map[string]string {
	row := make(map[string]string, len(knownColumns))
	for col := range knownColumns {
		row[col] = podField(p, col)
	}
	return row
}

func projectRows(rows []map[string]string, cols []string) [][]string {
	out := make([][]string, 0, len(rows))
	for _, row := range rows {
		projected := make([]string, len(cols))
		for i, col := range cols {
			projected[i] = row[strings.ToLower(col)]
		}
		out = append(out, projected)
	}
	return out
}

func applyLimit(rows [][]string, limit *int) [][]string {
	if limit == nil || *limit >= len(rows) {
		return rows
	}
	return rows[:*limit]
}

func applyOrderByLegacy(rows []map[string]string, order []sql.OrderItem) error {
	return applyOrderBy(rows, order, func(name string) (string, bool) {
		_, ok := knownColumns[strings.ToLower(name)]
		return "STRING", ok
	})
}

func applyOrderByCatalog(table catalog.TableSpec, rows []map[string]string, order []sql.OrderItem) error {
	return applyOrderBy(rows, order, func(name string) (string, bool) {
		col, ok := table.Column(name)
		if !ok {
			return "", false
		}
		return col.Type, true
	})
}

func applyOrderBy(rows []map[string]string, order []sql.OrderItem, typeOf func(string) (string, bool)) error {
	if len(order) == 0 {
		return nil
	}
	for _, item := range order {
		if _, ok := typeOf(item.Column); !ok {
			return fmt.Errorf("unknown column in ORDER BY: %q", item.Column)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		for _, item := range order {
			left := rows[i][strings.ToLower(item.Column)]
			right := rows[j][strings.ToLower(item.Column)]
			typ, _ := typeOf(item.Column)
			cmp := compareValues(left, right, typ)
			if cmp == 0 {
				continue
			}
			if item.Desc {
				return cmp > 0
			}
			return cmp < 0
		}
		return false
	})
	return nil
}

func compareValues(left, right, typ string) int {
	switch strings.ToUpper(typ) {
	case "INT":
		li, lerr := strconv.Atoi(left)
		ri, rerr := strconv.Atoi(right)
		if lerr == nil && rerr == nil {
			switch {
			case li < ri:
				return -1
			case li > ri:
				return 1
			default:
				return 0
			}
		}
	}
	switch {
	case left < right:
		return -1
	case left > right:
		return 1
	default:
		return 0
	}
}

func flattenAndTerms(expr sql.Expr) []sql.Expr {
	if expr == nil {
		return nil
	}
	switch e := expr.(type) {
	case *sql.AndExpr:
		out := make([]sql.Expr, 0, len(e.Terms))
		for _, term := range e.Terms {
			out = append(out, flattenAndTerms(term)...)
		}
		return out
	default:
		return []sql.Expr{expr}
	}
}

func rebuildAndExpr(terms []sql.Expr) sql.Expr {
	switch len(terms) {
	case 0:
		return nil
	case 1:
		return terms[0]
	default:
		return &sql.AndExpr{Terms: terms}
	}
}

func validateExprColumns(expr sql.Expr, known func(string) bool) error {
	switch e := expr.(type) {
	case *sql.BinaryExpr:
		if col, ok := e.L.(*sql.ColumnRef); ok && !known(col.Name) {
			return fmt.Errorf("unknown column in WHERE: %q", col.Name)
		}
		return nil
	case *sql.AndExpr:
		for _, term := range e.Terms {
			if err := validateExprColumns(term, known); err != nil {
				return err
			}
		}
		return nil
	default:
		return nil
	}
}

func splitMapLookup(name string) (string, string, bool) {
	base, key, ok := strings.Cut(strings.ToLower(name), ".")
	if !ok || base == "" || key == "" {
		return "", "", false
	}
	return base, key, true
}

func supportsLabelSelector(table catalog.TableSpec, base string) bool {
	for _, candidate := range table.Pushdown.LabelSelector {
		if strings.EqualFold(candidate, base) {
			return true
		}
	}
	return false
}

func eqStrings(expr sql.Expr, column string) []string {
	switch e := expr.(type) {
	case *sql.BinaryExpr:
		if e.Op != sql.OpEq {
			return nil
		}
		col, ok := e.L.(*sql.ColumnRef)
		if !ok || !strings.EqualFold(col.Name, column) {
			return nil
		}
		lit, ok := e.R.(*sql.StringLit)
		if !ok {
			return nil
		}
		return []string{lit.Value}
	case *sql.AndExpr:
		var out []string
		for _, term := range e.Terms {
			out = append(out, eqStrings(term, column)...)
		}
		return out
	default:
		return nil
	}
}

func firstEq(expr sql.Expr, column string) string {
	values := eqStrings(expr, column)
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func (e *Executor) listCatalogRows(ctx context.Context, plan *selectPlan) ([]map[string]string, error) {
	table := *plan.table
	switch strings.ToLower(table.Resource) {
	case "pods":
		items, err := e.client.CoreV1().Pods(plan.namespace).List(ctx, plan.list)
		if err != nil {
			return nil, fmt.Errorf("list pods for table %q: %w", table.Name, err)
		}
		rows := make([]map[string]string, 0, len(items.Items))
		for i := range items.Items {
			rows = append(rows, catalogRowFromPod(table, &items.Items[i]))
		}
		return rows, nil
	case "deployments":
		items, err := e.client.AppsV1().Deployments(plan.namespace).List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, fmt.Errorf("list deployments for table %q: %w", table.Name, err)
		}
		rows := make([]map[string]string, 0, len(items.Items))
		for i := range items.Items {
			rows = append(rows, catalogRowFromDeployment(table, &items.Items[i]))
		}
		return rows, nil
	case "services":
		items, err := e.client.CoreV1().Services(plan.namespace).List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, fmt.Errorf("list services for table %q: %w", table.Name, err)
		}
		rows := make([]map[string]string, 0, len(items.Items))
		for i := range items.Items {
			rows = append(rows, catalogRowFromService(table, &items.Items[i]))
		}
		return rows, nil
	case "nodes":
		items, err := e.client.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, fmt.Errorf("list nodes for table %q: %w", table.Name, err)
		}
		rows := make([]map[string]string, 0, len(items.Items))
		for i := range items.Items {
			rows = append(rows, catalogRowFromNode(table, &items.Items[i]))
		}
		return rows, nil
	case "events":
		items, err := e.client.CoreV1().Events(plan.namespace).List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, fmt.Errorf("list events for table %q: %w", table.Name, err)
		}
		rows := make([]map[string]string, 0, len(items.Items))
		for i := range items.Items {
			rows = append(rows, catalogRowFromEvent(table, &items.Items[i]))
		}
		return rows, nil
	default:
		return nil, fmt.Errorf("unsupported resource for table %q: %s", table.Name, table.Resource)
	}
}

func buildPodListOptions(table catalog.TableSpec, where sql.Expr) (string, metav1.ListOptions, sql.Expr, error) {
	namespace := ""
	if table.NamespaceScoped && strings.EqualFold(table.Pushdown.NamespaceColumn, "namespace") {
		namespace = firstEq(where, table.Pushdown.NamespaceColumn)
	}

	fieldMatches := make(map[string]string)
	labelMatches := make(map[string]string)
	residualTerms := make([]sql.Expr, 0)
	for _, term := range flattenAndTerms(where) {
		if be, ok := term.(*sql.BinaryExpr); ok && be.Op == sql.OpEq {
			col, ok := be.L.(*sql.ColumnRef)
			if !ok {
				residualTerms = append(residualTerms, term)
				continue
			}
			lit, ok := be.R.(*sql.StringLit)
			if !ok {
				residualTerms = append(residualTerms, term)
				continue
			}
			name := strings.ToLower(col.Name)
			if table.Pushdown.NamespaceColumn != "" && strings.EqualFold(name, table.Pushdown.NamespaceColumn) {
				if namespace == "" {
					namespace = lit.Value
				}
				continue
			}
			if fieldPath, ok := table.Pushdown.FieldSelectors[name]; ok {
				fieldMatches[fieldPath] = lit.Value
				continue
			}
			if base, key, ok := splitMapLookup(name); ok && supportsLabelSelector(table, base) {
				labelMatches[key] = lit.Value
				continue
			}
		}
		residualTerms = append(residualTerms, term)
	}

	listOptions := metav1.ListOptions{}
	if len(fieldMatches) > 0 {
		listOptions.FieldSelector = fields.Set(fieldMatches).AsSelector().String()
	}
	if len(labelMatches) > 0 {
		listOptions.LabelSelector = labels.Set(labelMatches).AsSelector().String()
	}
	return namespace, listOptions, rebuildAndExpr(residualTerms), nil
}

func catalogRowFromPod(table catalog.TableSpec, p *corev1.Pod) map[string]string {
	row := make(map[string]string, len(table.Columns))
	for _, col := range table.Columns {
		row[strings.ToLower(col.Name)] = podFieldPath(p, col.FieldPath)
	}
	return row
}

func catalogRowFromDeployment(table catalog.TableSpec, d *appsv1.Deployment) map[string]string {
	row := make(map[string]string, len(table.Columns))
	for _, col := range table.Columns {
		row[strings.ToLower(col.Name)] = deploymentFieldPath(d, col.FieldPath)
	}
	return row
}

func catalogRowFromService(table catalog.TableSpec, svc *corev1.Service) map[string]string {
	row := make(map[string]string, len(table.Columns))
	for _, col := range table.Columns {
		row[strings.ToLower(col.Name)] = serviceFieldPath(svc, col.FieldPath)
	}
	return row
}

func catalogRowFromNode(table catalog.TableSpec, node *corev1.Node) map[string]string {
	row := make(map[string]string, len(table.Columns))
	for _, col := range table.Columns {
		row[strings.ToLower(col.Name)] = nodeFieldPath(node, col.FieldPath)
	}
	return row
}

func catalogRowFromEvent(table catalog.TableSpec, event *corev1.Event) map[string]string {
	row := make(map[string]string, len(table.Columns))
	for _, col := range table.Columns {
		row[strings.ToLower(col.Name)] = eventFieldPath(event, col.FieldPath)
	}
	return row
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
