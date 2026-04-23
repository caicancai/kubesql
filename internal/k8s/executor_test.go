package k8s

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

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
