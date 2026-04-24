package k8s

import (
	"context"
	"fmt"
	"strings"

	"github.com/caicancai/kubernetes-sql-engine/internal/catalog"
	"github.com/caicancai/kubernetes-sql-engine/internal/sql"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type boundStatement interface {
	boundStatementNode()
}

type boundSelect struct {
	stmt  *sql.SelectStmt
	table *catalog.TableSpec
}

type boundCreate struct {
	stmt *sql.CreateTableStmt
}

type boundShowTables struct{}

type boundDescribe struct {
	table catalog.TableSpec
}

func (*boundSelect) boundStatementNode()     {}
func (*boundCreate) boundStatementNode()     {}
func (*boundShowTables) boundStatementNode() {}
func (*boundDescribe) boundStatementNode()   {}

type executionPlan interface {
	executionPlanNode()
}

type selectPlan struct {
	stmt       *sql.SelectStmt
	source     selectSource
	table      *catalog.TableSpec
	columns    []string
	namespace  string
	list       metav1.ListOptions
	residual   sql.Expr
}

type createCatalogPlan struct {
	stmt *sql.CreateTableStmt
}

type createPodPlan struct {
	stmt *sql.CreateTableStmt
}

type showTablesPlan struct{}

type describePlan struct {
	table catalog.TableSpec
}

func (*selectPlan) executionPlanNode()        {}
func (*createCatalogPlan) executionPlanNode() {}
func (*createPodPlan) executionPlanNode()     {}
func (*showTablesPlan) executionPlanNode()    {}
func (*describePlan) executionPlanNode()      {}

type selectSource string

const (
	selectSourceLegacy selectSource = "legacy_namespace"
	selectSourcePods   selectSource = "pods"
	selectSourceOther  selectSource = "catalog"
)

func (e *Executor) bindStatement(stmt sql.Statement) (boundStatement, error) {
	switch s := stmt.(type) {
	case *sql.SelectStmt:
		if table, ok := e.catalog.Resolve(s.From); ok {
			return &boundSelect{stmt: s, table: &table}, nil
		}
		return &boundSelect{stmt: s}, nil
	case *sql.CreateTableStmt:
		return &boundCreate{stmt: s}, nil
	case *sql.ShowTablesStmt:
		return &boundShowTables{}, nil
	case *sql.DescribeTableStmt:
		table, ok := e.catalog.Resolve(s.Name)
		if !ok {
			return nil, fmt.Errorf("unknown table %q", s.Name)
		}
		return &boundDescribe{table: table}, nil
	default:
		return nil, fmt.Errorf("unsupported statement")
	}
}

func (e *Executor) planStatement(bound boundStatement) (executionPlan, error) {
	switch b := bound.(type) {
	case *boundSelect:
		return e.planSelect(b)
	case *boundCreate:
		if strings.EqualFold(b.stmt.Settings["resource"], "pod") {
			return &createPodPlan{stmt: b.stmt}, nil
		}
		return &createCatalogPlan{stmt: b.stmt}, nil
	case *boundShowTables:
		return &showTablesPlan{}, nil
	case *boundDescribe:
		return &describePlan{table: b.table}, nil
	default:
		return nil, fmt.Errorf("unsupported bound statement")
	}
}

func (e *Executor) planSelect(bound *boundSelect) (*selectPlan, error) {
	stmt := bound.stmt
	if bound.table == nil {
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
		return &selectPlan{
			stmt:      stmt,
			source:    selectSourceLegacy,
			columns:   cols,
			namespace: stmt.From,
			residual:  stmt.Where,
		}, nil
	}

	table := *bound.table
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

	plan := &selectPlan{
		stmt:    stmt,
		source:  selectSourceOther,
		table:   &table,
		columns: cols,
	}
	if strings.EqualFold(table.Resource, "pods") {
		namespace, listOptions, residual, err := buildPodListOptions(table, stmt.Where)
		if err != nil {
			return nil, err
		}
		plan.source = selectSourcePods
		plan.namespace = namespace
		plan.list = listOptions
		plan.residual = residual
		return plan, nil
	}
	if table.NamespaceScoped {
		plan.namespace = firstEq(stmt.Where, "namespace")
	}
	plan.residual = stmt.Where
	return plan, nil
}

func (e *Executor) executePlan(ctx context.Context, plan executionPlan) (*ResultSet, error) {
	switch p := plan.(type) {
	case *selectPlan:
		switch p.source {
		case selectSourceLegacy:
			return e.executeNamespaceSelectPlan(ctx, p)
		default:
			return e.executeCatalogSelectPlan(ctx, p)
		}
	case *createCatalogPlan:
		return e.executeCatalogCreate(p.stmt)
	case *createPodPlan:
		return e.executeCreatePod(ctx, p.stmt)
	case *showTablesPlan:
		return e.executeShowTables(), nil
	case *describePlan:
		return e.executeDescribeTable(p.table), nil
	default:
		return nil, fmt.Errorf("unsupported plan")
	}
}
