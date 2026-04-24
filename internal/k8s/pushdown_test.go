package k8s

import (
	"context"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/caicancai/kubernetes-sql-engine/internal/sql"
)

func podListAction(t *testing.T, client *fake.Clientset) k8stesting.ListAction {
	t.Helper()
	for _, action := range client.Actions() {
		if action.GetVerb() == "list" && action.GetResource().Resource == "pods" {
			la, ok := action.(k8stesting.ListAction)
			if !ok {
				t.Fatalf("pod list action is not a ListAction: %#v", action)
			}
			return la
		}
	}
	t.Fatalf("no pod list action recorded; actions = %#v", client.Actions())
	return nil
}

func TestPushdownNameOnlyProducesMetadataNameSelector(t *testing.T) {
	client := fake.NewSimpleClientset(
		pod("default", "demo-nginx", corev1.PodRunning),
		pod("default", "k3s-test", corev1.PodRunning),
	)
	exec := NewExecutor(client)

	stmt, err := sql.Parse("SELECT name FROM pods WHERE name = 'demo-nginx'")
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if _, err := exec.Execute(context.Background(), stmt); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	la := podListAction(t, client)
	if got := la.GetNamespace(); got != "" {
		t.Fatalf("namespace = %q, want empty (cross-namespace list)", got)
	}
	if got := la.GetListRestrictions().Fields.String(); !strings.Contains(got, "metadata.name=demo-nginx") {
		t.Fatalf("field selector = %q, want metadata.name=demo-nginx", got)
	}
	if got := la.GetListRestrictions().Labels.String(); got != "" {
		t.Fatalf("label selector = %q, want empty (no labels[...] in WHERE)", got)
	}
}

func TestPushdownNoWhereSkipsAllSelectors(t *testing.T) {
	client := fake.NewSimpleClientset(
		pod("default", "demo-nginx", corev1.PodRunning),
		pod("kube-system", "coredns", corev1.PodRunning),
	)
	exec := NewExecutor(client)

	stmt, err := sql.Parse("SELECT name FROM pods")
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if _, err := exec.Execute(context.Background(), stmt); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	la := podListAction(t, client)
	if got := la.GetNamespace(); got != "" {
		t.Fatalf("namespace = %q, want empty", got)
	}
	if got := la.GetListRestrictions().Fields.String(); got != "" {
		t.Fatalf("field selector = %q, want empty", got)
	}
	if got := la.GetListRestrictions().Labels.String(); got != "" {
		t.Fatalf("label selector = %q, want empty", got)
	}
}

func TestPushdownMixedFieldAndLabelSelectors(t *testing.T) {
	client := fake.NewSimpleClientset(
		pod("default", "demo-nginx", corev1.PodRunning),
	)
	exec := NewExecutor(client)

	stmt, err := sql.Parse("SELECT name FROM pods WHERE namespace = 'default' AND status = 'Running' AND labels['owner'] = 'kubesql'")
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if _, err := exec.Execute(context.Background(), stmt); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	la := podListAction(t, client)
	if got := la.GetNamespace(); got != "default" {
		t.Fatalf("namespace = %q, want default", got)
	}
	if got := la.GetListRestrictions().Fields.String(); !strings.Contains(got, "status.phase=Running") {
		t.Fatalf("field selector = %q, want status.phase=Running", got)
	}
	if got := la.GetListRestrictions().Labels.String(); !strings.Contains(got, "owner=kubesql") {
		t.Fatalf("label selector = %q, want owner=kubesql", got)
	}
}

func TestPushdownResidualFiltersWhenColumnIsUnpushable(t *testing.T) {
	// pod_ip has no pushdown entry, so the predicate must stay as an in-memory
	// residual filter. The fake client returns every pod regardless of
	// selectors, so correct rowcount proves the residual path ran.
	running := pod("default", "demo-nginx", corev1.PodRunning)
	pending := pod("default", "demo-pending", corev1.PodPending)
	pending.Status.PodIP = "10.0.0.2"
	client := fake.NewSimpleClientset(running, pending)
	exec := NewExecutor(client)

	stmt, err := sql.Parse("SELECT name,pod_ip FROM pods WHERE pod_ip = '10.0.0.2'")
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
	if rs.Rows[0][0] != "demo-pending" || rs.Rows[0][1] != "10.0.0.2" {
		t.Fatalf("row = %#v", rs.Rows[0])
	}

	la := podListAction(t, client)
	if got := la.GetListRestrictions().Fields.String(); got != "" {
		t.Fatalf("field selector = %q, want empty (pod_ip is not pushable)", got)
	}
}
