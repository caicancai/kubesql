package sql

// Statement is any top-level SQL statement supported by kubesql.
type Statement interface {
	statementNode()
}

// SelectStmt represents a parsed SELECT statement.
//
// Supported shape:
//
//	SELECT ( "*" | identList ) FROM <table-or-namespace> [ WHERE <predicate> ]
//
// The AST is kept intentionally general so we can extend to
// ORDER BY / LIMIT / richer predicates without reshuffling callers.
type SelectStmt struct {
	Columns []string    // nil means "*"
	From    string      // catalog table name, falling back to namespace name
	Where   Expr        // nil means no WHERE clause
	OrderBy []OrderItem // empty means no ORDER BY
	Limit   *int        // nil means no LIMIT
}

// IsStar returns true when the SELECT list is "*".
func (s *SelectStmt) IsStar() bool {
	return len(s.Columns) == 0
}

// CreateTableStmt registers a catalog table. It does not create Kubernetes
// objects; it maps SQL columns to fields on a Kubernetes resource.
type CreateTableStmt struct {
	Name     string
	Columns  []ColumnDef
	Settings map[string]string
}

// ShowTablesStmt lists registered SQL tables.
type ShowTablesStmt struct{}

// DescribeTableStmt returns schema information for one table.
type DescribeTableStmt struct {
	Name string
}

// OrderItem describes one ORDER BY entry.
type OrderItem struct {
	Column string
	Desc   bool
}

// ColumnDef maps one SQL column to a Kubernetes object field path.
type ColumnDef struct {
	Name      string
	Type      string
	FieldPath []string
	Value     string
}

func (*SelectStmt) statementNode()      {}
func (*CreateTableStmt) statementNode() {}
func (*ShowTablesStmt) statementNode()  {}
func (*DescribeTableStmt) statementNode() {}

// Expr is any boolean/scalar expression appearing in WHERE.
// Kept small on purpose — extend by adding new node types
// (BinaryExpr operators, logical AND/OR, IN, …).
type Expr interface {
	exprNode()
}

// ColumnRef references a projectable column like `status`, `name`, or `node`.
// labels['key'] / annotations['key'] can be modeled later as their own nodes.
type ColumnRef struct {
	Name string
}

// StringLit is a single-quoted string literal such as 'Running'.
type StringLit struct {
	Value string
}

// BinOp enumerates supported comparison operators. Only Eq is supported today;
// adding Ne/Lt/Gt/… is a matter of parser + evaluator updates.
type BinOp int

const (
	OpEq BinOp = iota
)

// BinaryExpr is `L <op> R`.
type BinaryExpr struct {
	Op BinOp
	L  Expr
	R  Expr
}

// AndExpr is a conjunction over one or more predicates.
type AndExpr struct {
	Terms []Expr
}

func (*ColumnRef) exprNode()  {}
func (*StringLit) exprNode()  {}
func (*BinaryExpr) exprNode() {}
func (*AndExpr) exprNode()    {}
