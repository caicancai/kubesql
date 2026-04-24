package k8s

import (
	"context"
	"testing"

	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/caicancai/kubernetes-sql-engine/internal/sql"
)

func eventsListAction(t *testing.T, client *fake.Clientset) k8stesting.ListAction {
	t.Helper()
	for _, action := range client.Actions() {
		if action.GetVerb() == "list" && action.GetResource().Resource == "events" {
			la, ok := action.(k8stesting.ListAction)
			if !ok {
				t.Fatalf("event list action is not a ListAction: %#v", action)
			}
			return la
		}
	}
	t.Fatalf("no event list action recorded; actions = %#v", client.Actions())
	return nil
}

func TestEventsNamespaceScopedListAction(t *testing.T) {
	client := fake.NewSimpleClientset(
		event("default", "ev1", "Started", "Normal", "demo-nginx", "Container started"),
	)
	exec := NewExecutor(client)

	stmt, err := sql.Parse("SELECT name FROM events WHERE namespace = 'default'")
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if _, err := exec.Execute(context.Background(), stmt); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	la := eventsListAction(t, client)
	if got := la.GetNamespace(); got != "default" {
		t.Fatalf("namespace = %q, want default", got)
	}
	// events has no PushdownSpec, so no selectors should appear on the list.
	if got := la.GetListRestrictions().Fields.String(); got != "" {
		t.Fatalf("field selector = %q, want empty (events has no pushdown)", got)
	}
	if got := la.GetListRestrictions().Labels.String(); got != "" {
		t.Fatalf("label selector = %q, want empty (events has no pushdown)", got)
	}
}

func TestEventsCrossNamespaceWhenNoWhere(t *testing.T) {
	client := fake.NewSimpleClientset(
		event("default", "ev1", "Started", "Normal", "demo-nginx", "Container started"),
		event("kube-system", "ev2", "Killing", "Warning", "coredns", "Killing container"),
	)
	exec := NewExecutor(client)

	stmt, err := sql.Parse("SELECT name,namespace,reason FROM events")
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	rs, err := exec.Execute(context.Background(), stmt)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if got := len(rs.Rows); got != 2 {
		t.Fatalf("len(Rows) = %d, want 2: %#v", got, rs.Rows)
	}

	la := eventsListAction(t, client)
	if got := la.GetNamespace(); got != "" {
		t.Fatalf("namespace = %q, want empty (cross-namespace list)", got)
	}
}

func TestEventsResidualFilterOnReason(t *testing.T) {
	// events has no PushdownSpec, so `reason` can only be enforced via the
	// residual predicate path. This guards the case where a future change
	// accidentally drops `where` from the residual return path.
	client := fake.NewSimpleClientset(
		event("default", "ev-started", "Started", "Normal", "demo-nginx", "Container started"),
		event("default", "ev-failed", "Failed", "Warning", "demo-nginx", "Container failed"),
	)
	exec := NewExecutor(client)

	stmt, err := sql.Parse("SELECT name,reason FROM events WHERE namespace = 'default' AND reason = 'Failed'")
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
	if rs.Rows[0][0] != "ev-failed" || rs.Rows[0][1] != "Failed" {
		t.Fatalf("row = %#v", rs.Rows[0])
	}
}
