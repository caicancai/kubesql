package sql

import "testing"

func TestParseSelectWithWhere(t *testing.T) {
	stmt, err := Parse("SELECT name,status FROM pod WHERE namespace = 'default'")
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	selectStmt, ok := stmt.(*SelectStmt)
	if !ok {
		t.Fatalf("Parse() returned %T, want *SelectStmt", stmt)
	}
	if selectStmt.From != "pod" {
		t.Fatalf("From = %q, want pod", selectStmt.From)
	}
	if len(selectStmt.Columns) != 2 || selectStmt.Columns[0] != "name" || selectStmt.Columns[1] != "status" {
		t.Fatalf("Columns = %#v", selectStmt.Columns)
	}
	if selectStmt.Where == nil {
		t.Fatalf("Where is nil")
	}
}

func TestParseCreateTable(t *testing.T) {
	stmt, err := Parse(`CREATE TABLE pod (
  name STRING FIELD metadata.name,
  namespace STRING FIELD metadata.namespace,
  labels MAP FIELD metadata.labels,
  status STRING FIELD status.phase
) SETTINGS (
  resource = 'pods',
  api_version = 'v1',
  namespace_scoped = true
);`)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	createStmt, ok := stmt.(*CreateTableStmt)
	if !ok {
		t.Fatalf("Parse() returned %T, want *CreateTableStmt", stmt)
	}
	if createStmt.Name != "pod" {
		t.Fatalf("Name = %q, want pod", createStmt.Name)
	}
	if got := len(createStmt.Columns); got != 4 {
		t.Fatalf("len(Columns) = %d, want 4", got)
	}
	if got := createStmt.Columns[0].FieldPath; len(got) != 2 || got[0] != "metadata" || got[1] != "name" {
		t.Fatalf("first FieldPath = %#v", got)
	}
	if createStmt.Settings["resource"] != "pods" || createStmt.Settings["namespace_scoped"] != "true" {
		t.Fatalf("Settings = %#v", createStmt.Settings)
	}
}

func TestParseCreateTableWithValues(t *testing.T) {
	stmt, err := Parse(`CREATE TABLE demo-nginx (
  image STRING VALUE 'nginx:1.25',
  port INT VALUE 80
) SETTINGS (
  resource = 'pod',
  namespace = 'default'
)`)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	createStmt, ok := stmt.(*CreateTableStmt)
	if !ok {
		t.Fatalf("Parse() returned %T, want *CreateTableStmt", stmt)
	}
	if createStmt.Name != "demo-nginx" {
		t.Fatalf("Name = %q, want demo-nginx", createStmt.Name)
	}
	if createStmt.Columns[0].Value != "nginx:1.25" || createStmt.Columns[1].Value != "80" {
		t.Fatalf("Columns = %#v", createStmt.Columns)
	}
	if createStmt.Settings["resource"] != "pod" || createStmt.Settings["namespace"] != "default" {
		t.Fatalf("Settings = %#v", createStmt.Settings)
	}
}

func TestParseRejectsUnclosedQuotes(t *testing.T) {
	for _, query := range []string{
		`SELECT * FROM "kube-system`,
		`SELECT * FROM pod WHERE status = 'Running`,
	} {
		if _, err := Parse(query); err == nil {
			t.Fatalf("Parse(%q) succeeded, want error", query)
		}
	}
}

func TestParseRejectsEmptyIdentifier(t *testing.T) {
	if _, err := Parse(`SELECT * FROM ""`); err == nil {
		t.Fatalf("Parse() succeeded, want error")
	}
}
