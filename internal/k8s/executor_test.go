package k8s

import (
	"context"
	"strconv"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/caicancai/kubernetes-sql-engine/internal/sql"
)

func TestExecuteCatalogSelectPods(t *testing.T) {
	exec := NewExecutor(fake.NewSimpleClientset(
		pod("default", "demo-nginx", corev1.PodRunning),
		pod("other", "demo-pending", corev1.PodPending),
	))

	stmt, err := sql.Parse("SELECT name,status,namespace FROM pod WHERE namespace = 'default'")
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	rs, err := exec.Execute(context.Background(), stmt)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if got := len(rs.Rows); got != 1 {
		t.Fatalf("len(Rows) = %d, want 1: %#v", got, rs.Rows)
	}
	if rs.Rows[0][0] != "demo-nginx" || rs.Rows[0][1] != "Running" || rs.Rows[0][2] != "default" {
		t.Fatalf("row = %#v", rs.Rows[0])
	}
}

func TestExecuteCreateTableWithMetadataMapFields(t *testing.T) {
	exec := NewExecutor(fake.NewSimpleClientset(pod("default", "demo-nginx", corev1.PodRunning)))

	createStmt, err := sql.Parse(`CREATE TABLE pod (
  name STRING FIELD metadata.name,
  namespace STRING FIELD metadata.namespace,
  labels MAP FIELD metadata.labels,
  annotations MAP FIELD metadata.annotations,
  created_at TIME FIELD metadata.creationTimestamp,
  status STRING FIELD status.phase,
  node STRING FIELD spec.nodeName
) SETTINGS (
  resource = 'pods',
  api_version = 'v1'
)`)
	if err != nil {
		t.Fatalf("Parse(create) error = %v", err)
	}
	if _, err := exec.Execute(context.Background(), createStmt); err != nil {
		t.Fatalf("Execute(create) error = %v", err)
	}

	selectStmt, err := sql.Parse("SELECT name,labels,annotations,status FROM pod WHERE namespace = 'default'")
	if err != nil {
		t.Fatalf("Parse(select) error = %v", err)
	}
	rs, err := exec.Execute(context.Background(), selectStmt)
	if err != nil {
		t.Fatalf("Execute(select) error = %v", err)
	}
	if got := len(rs.Rows); got != 1 {
		t.Fatalf("len(Rows) = %d, want 1: %#v", got, rs.Rows)
	}
	if rs.Rows[0][0] != "demo-nginx" || rs.Rows[0][1] != "app=demo-nginx" || rs.Rows[0][2] != "owner=kubesql" || rs.Rows[0][3] != "Running" {
		t.Fatalf("row = %#v", rs.Rows[0])
	}
}

func TestExecuteCreateTableCreatesPod(t *testing.T) {
	client := fake.NewSimpleClientset()
	exec := NewExecutor(client)

	createStmt, err := sql.Parse(`CREATE TABLE demo-nginx (
  image STRING VALUE 'nginx:1.25',
  port INT VALUE 80,
  env MAP VALUE 'ENV=demo',
  cpu STRING VALUE '100m',
  memory STRING VALUE '128Mi'
) SETTINGS (
  resource = 'pod',
  namespace = 'default',
  labels = 'app=demo-nginx',
  restart_policy = 'Always'
)`)
	if err != nil {
		t.Fatalf("Parse(create) error = %v", err)
	}
	rs, err := exec.Execute(context.Background(), createStmt)
	if err != nil {
		t.Fatalf("Execute(create) error = %v", err)
	}
	if rs.Rows[0][0] != "created" || rs.Rows[0][1] != "default" || rs.Rows[0][2] != "demo-nginx" {
		t.Fatalf("create row = %#v", rs.Rows[0])
	}

	created, err := client.CoreV1().Pods("default").Get(context.Background(), "demo-nginx", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("Get(created pod) error = %v", err)
	}
	if created.Spec.Containers[0].Image != "nginx:1.25" {
		t.Fatalf("image = %q", created.Spec.Containers[0].Image)
	}
	if got := created.Spec.Containers[0].Ports[0].ContainerPort; got != 80 {
		t.Fatalf("port = %d, want 80", got)
	}
	if got := created.Labels["app"]; got != "demo-nginx" {
		t.Fatalf("label app = %q", got)
	}
}

func TestExecuteCreateTableRegistersCatalogTable(t *testing.T) {
	exec := NewExecutor(fake.NewSimpleClientset(pod("default", "demo-nginx", corev1.PodRunning)))

	createStmt, err := sql.Parse(`CREATE TABLE pod_view (
  pod_name STRING FIELD metadata.name,
  phase STRING FIELD status.phase
) SETTINGS (
  resource = 'pods',
  api_version = 'v1',
  namespace_scoped = true
)`)
	if err != nil {
		t.Fatalf("Parse(create) error = %v", err)
	}
	createRS, err := exec.Execute(context.Background(), createStmt)
	if err != nil {
		t.Fatalf("Execute(create) error = %v", err)
	}
	if got := createRS.Rows[0][0]; got != "registered" {
		t.Fatalf("create status = %q, want registered", got)
	}

	selectStmt, err := sql.Parse("SELECT pod_name,phase FROM pod_view WHERE phase = 'Running'")
	if err != nil {
		t.Fatalf("Parse(select) error = %v", err)
	}
	rs, err := exec.Execute(context.Background(), selectStmt)
	if err != nil {
		t.Fatalf("Execute(select) error = %v", err)
	}
	if got := len(rs.Rows); got != 1 {
		t.Fatalf("len(Rows) = %d, want 1: %#v", got, rs.Rows)
	}
	if rs.Rows[0][0] != "demo-nginx" || rs.Rows[0][1] != "Running" {
		t.Fatalf("row = %#v", rs.Rows[0])
	}
}

func TestExecuteLegacyNamespacePathStillWorks(t *testing.T) {
	exec := NewExecutor(fake.NewSimpleClientset(pod("default", "demo-nginx", corev1.PodRunning)))

	stmt, err := sql.Parse("SELECT name,status FROM default WHERE status = 'Running'")
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	rs, err := exec.Execute(context.Background(), stmt)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if got := len(rs.Rows); got != 1 {
		t.Fatalf("len(Rows) = %d, want 1: %#v", got, rs.Rows)
	}
	if rs.Rows[0][0] != "demo-nginx" || rs.Rows[0][1] != "Running" {
		t.Fatalf("row = %#v", rs.Rows[0])
	}
}

func TestExecuteShowTablesAndDescribe(t *testing.T) {
	exec := NewExecutor(fake.NewSimpleClientset())

	showStmt, err := sql.Parse("SHOW TABLES")
	if err != nil {
		t.Fatalf("Parse(show) error = %v", err)
	}
	showRS, err := exec.Execute(context.Background(), showStmt)
	if err != nil {
		t.Fatalf("Execute(show) error = %v", err)
	}
	if len(showRS.Rows) < 5 {
		t.Fatalf("SHOW TABLES rows = %#v", showRS.Rows)
	}
	for _, row := range showRS.Rows {
		if row[0] == "pod" {
			t.Fatalf("SHOW TABLES leaked alias row: %#v", showRS.Rows)
		}
	}

	describeStmt, err := sql.Parse("DESCRIBE deployments")
	if err != nil {
		t.Fatalf("Parse(describe) error = %v", err)
	}
	describeRS, err := exec.Execute(context.Background(), describeStmt)
	if err != nil {
		t.Fatalf("Execute(describe) error = %v", err)
	}
	if got := describeRS.Rows[0][0]; got != "name" {
		t.Fatalf("first describe row = %#v", describeRS.Rows[0])
	}

	describeAliasStmt, err := sql.Parse("DESCRIBE pod")
	if err != nil {
		t.Fatalf("Parse(describe alias) error = %v", err)
	}
	describeAliasRS, err := exec.Execute(context.Background(), describeAliasStmt)
	if err != nil {
		t.Fatalf("Execute(describe alias) error = %v", err)
	}
	if got := describeAliasRS.Rows[0][0]; got != "name" {
		t.Fatalf("first describe alias row = %#v", describeAliasRS.Rows[0])
	}
}

func TestExecuteCatalogSelectDeploymentsWithOrderAndLimit(t *testing.T) {
	replicas1 := int32(3)
	replicas2 := int32(1)
	exec := NewExecutor(fake.NewSimpleClientset(
		deployment("default", "api", replicas1, 3, 2, 3, []string{"nginx:1.25"}),
		deployment("default", "worker", replicas2, 1, 1, 1, []string{"busybox:1.36"}),
	))

	stmt, err := sql.Parse("SELECT name,replicas FROM deployments WHERE namespace = 'default' ORDER BY replicas DESC LIMIT 1")
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	rs, err := exec.Execute(context.Background(), stmt)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if got := len(rs.Rows); got != 1 {
		t.Fatalf("len(Rows) = %d, want 1: %#v", got, rs.Rows)
	}
	if rs.Rows[0][0] != "api" || rs.Rows[0][1] != "3" {
		t.Fatalf("row = %#v", rs.Rows[0])
	}
}

func TestExecuteCatalogSelectEvents(t *testing.T) {
	exec := NewExecutor(fake.NewSimpleClientset(event("default", "demo-event", "Started", "Normal", "demo-nginx", "Container started")))

	stmt, err := sql.Parse("SELECT name,reason,type,regarding FROM events WHERE namespace = 'default'")
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	rs, err := exec.Execute(context.Background(), stmt)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if got := len(rs.Rows); got != 1 {
		t.Fatalf("len(Rows) = %d, want 1: %#v", got, rs.Rows)
	}
	if rs.Rows[0][0] != "demo-event" || rs.Rows[0][1] != "Started" || rs.Rows[0][2] != "Normal" || rs.Rows[0][3] != "demo-nginx" {
		t.Fatalf("row = %#v", rs.Rows[0])
	}
}

func TestExecuteCatalogSelectPodsPushesFieldSelectors(t *testing.T) {
	client := fake.NewSimpleClientset(
		pod("default", "demo-nginx", corev1.PodRunning),
		pod("default", "k3s-test", corev1.PodRunning),
	)
	exec := NewExecutor(client)

	stmt, err := sql.Parse("SELECT name,status,node FROM pods WHERE namespace = 'default' AND status = 'Running' AND node = 'node-1'")
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if _, err := exec.Execute(context.Background(), stmt); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	var listAction k8stesting.ListAction
	found := false
	for _, action := range client.Actions() {
		if action.GetVerb() == "list" && action.GetResource().Resource == "pods" {
			listAction, found = action.(k8stesting.ListAction)
			break
		}
	}
	if !found {
		t.Fatalf("expected pod list action, got %#v", client.Actions())
	}
	if got := listAction.GetNamespace(); got != "default" {
		t.Fatalf("namespace = %q, want default", got)
	}
	fieldSelector := listAction.GetListRestrictions().Fields.String()
	if !strings.Contains(fieldSelector, "status.phase=Running") {
		t.Fatalf("field selector = %q, want status.phase=Running", fieldSelector)
	}
	if !strings.Contains(fieldSelector, "spec.nodeName=node-1") {
		t.Fatalf("field selector = %q, want spec.nodeName=node-1", fieldSelector)
	}
}

func TestExecuteCatalogSelectPodsPushesLabelSelectors(t *testing.T) {
	client := fake.NewSimpleClientset(
		pod("default", "demo-nginx", corev1.PodRunning),
		pod("default", "k3s-test", corev1.PodRunning),
	)
	exec := NewExecutor(client)

	stmt, err := sql.Parse("SELECT name FROM pods WHERE labels['app'] = 'demo-nginx'")
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	rs, err := exec.Execute(context.Background(), stmt)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if got := len(rs.Rows); got != 1 || rs.Rows[0][0] != "demo-nginx" {
		t.Fatalf("rows = %#v, want single demo-nginx row", rs.Rows)
	}

	var listAction k8stesting.ListAction
	found := false
	for _, action := range client.Actions() {
		if action.GetVerb() == "list" && action.GetResource().Resource == "pods" {
			listAction, found = action.(k8stesting.ListAction)
			break
		}
	}
	if !found {
		t.Fatalf("expected pod list action, got %#v", client.Actions())
	}
	labelSelector := listAction.GetListRestrictions().Labels.String()
	if !strings.Contains(labelSelector, "app=demo-nginx") {
		t.Fatalf("label selector = %q, want app=demo-nginx", labelSelector)
	}
}

func pod(namespace, name string, phase corev1.PodPhase) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
			Labels: map[string]string{
				"app": name,
			},
			Annotations: map[string]string{
				"owner": "kubesql",
			},
		},
		Spec: corev1.PodSpec{
			NodeName:   "node-1",
			Containers: []corev1.Container{{Name: "app", Image: "nginx:1.25"}},
		},
		Status: corev1.PodStatus{
			Phase: phase,
			PodIP: "10.0.0.1",
		},
	}
}

func deployment(namespace, name string, replicas int32, ready int32, available int32, updated int32, images []string) *appsv1.Deployment {
	containers := make([]corev1.Container, 0, len(images))
	for i, image := range images {
		containers = append(containers, corev1.Container{
			Name:  "c" + strconv.Itoa(i),
			Image: image,
			Resources: corev1.ResourceRequirements{
				Requests: corev1.ResourceList{
					corev1.ResourceCPU: resource.MustParse("100m"),
				},
			},
		})
	}
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					Containers: containers,
				},
			},
		},
		Status: appsv1.DeploymentStatus{
			ReadyReplicas:     ready,
			AvailableReplicas: available,
			UpdatedReplicas:   updated,
		},
	}
}

func event(namespace, name, reason, eventType, regarding, message string) *corev1.Event {
	return &corev1.Event{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
		},
		Reason:  reason,
		Type:    eventType,
		Message: message,
		InvolvedObject: corev1.ObjectReference{
			Name: regarding,
		},
		LastTimestamp: metav1.Now(),
	}
}
