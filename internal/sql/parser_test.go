package sql

import "testing"

func TestParseSelectWithWhere(t *testing.T) {
	stmt, err := Parse("SELECT name,status FROM pod WHERE namespace = 'default' AND status = 'Running' ORDER BY name DESC LIMIT 5")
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
	andExpr, ok := selectStmt.Where.(*AndExpr)
	if !ok || len(andExpr.Terms) != 2 {
		t.Fatalf("Where = %#v, want 2-term AndExpr", selectStmt.Where)
	}
	if len(selectStmt.OrderBy) != 1 || selectStmt.OrderBy[0].Column != "name" || !selectStmt.OrderBy[0].Desc {
		t.Fatalf("OrderBy = %#v", selectStmt.OrderBy)
	}
	if selectStmt.Limit == nil || *selectStmt.Limit != 5 {
		t.Fatalf("Limit = %#v, want 5", selectStmt.Limit)
	}
}

func TestParseShowTablesAndDescribe(t *testing.T) {
	stmt, err := Parse("SHOW TABLES")
	if err != nil {
		t.Fatalf("Parse(SHOW TABLES) error = %v", err)
	}
	if _, ok := stmt.(*ShowTablesStmt); !ok {
		t.Fatalf("Parse() returned %T, want *ShowTablesStmt", stmt)
	}

	stmt, err = Parse("DESCRIBE pods")
	if err != nil {
		t.Fatalf("Parse(DESCRIBE) error = %v", err)
	}
	describeStmt, ok := stmt.(*DescribeTableStmt)
	if !ok {
		t.Fatalf("Parse() returned %T, want *DescribeTableStmt", stmt)
	}
	if describeStmt.Name != "pods" {
		t.Fatalf("Name = %q, want pods", describeStmt.Name)
	}
}

func TestParseSelectWithLabelLookup(t *testing.T) {
	stmt, err := Parse("SELECT name FROM pods WHERE labels['app'] = 'demo-nginx'")
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	selectStmt, ok := stmt.(*SelectStmt)
	if !ok {
		t.Fatalf("Parse() returned %T, want *SelectStmt", stmt)
	}
	be, ok := selectStmt.Where.(*BinaryExpr)
	if !ok {
		t.Fatalf("Where = %#v, want *BinaryExpr", selectStmt.Where)
	}
	col, ok := be.L.(*ColumnRef)
	if !ok || col.Name != "labels.app" {
		t.Fatalf("column ref = %#v, want labels.app", be.L)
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
	stmt, err := Parse(`CREATE POD demo-nginx (
  image STRING VALUE 'nginx:1.25',
  port INT VALUE 80
) SETTINGS (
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
