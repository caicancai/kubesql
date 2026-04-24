package catalog

import (
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/caicancai/kubernetes-sql-engine/internal/sql"
)

// Catalog stores runtime table definitions. Tables map SQL columns to fields
// on Kubernetes resources; no user data is stored here.
type Catalog struct {
	mu     sync.RWMutex
	tables map[string]TableSpec
	alias  map[string]string
}

// TableSpec describes one SQL table backed by a Kubernetes resource.
type TableSpec struct {
	Name            string
	Resource        string
	APIVersion      string
	NamespaceScoped bool
	Pushdown        PushdownSpec
	Columns         []ColumnSpec
}

// PushdownSpec declares which SQL filters can be lowered into backend-native
// list constraints instead of always being evaluated as residual predicates.
type PushdownSpec struct {
	NamespaceColumn string
	FieldSelectors  map[string]string
	LabelSelector   []string
}

// ColumnSpec maps one SQL column to a Kubernetes object field path.
type ColumnSpec struct {
	Name      string
	Type      string
	FieldPath []string
}

// New returns a catalog preloaded with kubesql built-in tables.
func New() *Catalog {
	c := &Catalog{
		tables: make(map[string]TableSpec),
		alias:  make(map[string]string),
	}
	_ = c.Register(BuiltinPods())
	_ = c.RegisterAlias("pod", "pods")
	_ = c.Register(BuiltinDeployments())
	_ = c.Register(BuiltinServices())
	_ = c.Register(BuiltinNodes())
	_ = c.Register(BuiltinEvents())
	return c
}

// Register adds or replaces a table definition.
func (c *Catalog) Register(spec TableSpec) error {
	if spec.Name == "" {
		return fmt.Errorf("table name is required")
	}
	if spec.Resource == "" {
		return fmt.Errorf("resource is required for table %q", spec.Name)
	}
	if len(spec.Columns) == 0 {
		return fmt.Errorf("table %q requires at least one column", spec.Name)
	}
	seen := make(map[string]struct{}, len(spec.Columns))
	for _, col := range spec.Columns {
		name := normalize(col.Name)
		if name == "" {
			return fmt.Errorf("table %q has an empty column name", spec.Name)
		}
		if _, ok := seen[name]; ok {
			return fmt.Errorf("table %q has duplicate column %q", spec.Name, col.Name)
		}
		if len(col.FieldPath) == 0 {
			return fmt.Errorf("column %q requires a FIELD path", col.Name)
		}
		seen[name] = struct{}{}
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.tables[normalize(spec.Name)] = cloneSpec(spec)
	return nil
}

// RegisterAlias adds a non-discoverable alias that resolves to an existing or
// future canonical table. Aliases are accepted by Resolve but never returned by
// List, which keeps SHOW TABLES / DESCRIBE centered on formal table names.
func (c *Catalog) RegisterAlias(alias, target string) error {
	if normalize(alias) == "" || normalize(target) == "" {
		return fmt.Errorf("alias and target are required")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.alias[normalize(alias)] = normalize(target)
	return nil
}

// RegisterCreate registers a table from a parsed CREATE TABLE statement.
func (c *Catalog) RegisterCreate(stmt *sql.CreateTableStmt) (*TableSpec, error) {
	spec := TableSpec{
		Name:            stmt.Name,
		Resource:        stmt.Settings["resource"],
		APIVersion:      stmt.Settings["api_version"],
		NamespaceScoped: strings.EqualFold(stmt.Settings["namespace_scoped"], "true"),
		Columns:         make([]ColumnSpec, 0, len(stmt.Columns)),
	}
	for _, col := range stmt.Columns {
		spec.Columns = append(spec.Columns, ColumnSpec{
			Name:      col.Name,
			Type:      col.Type,
			FieldPath: append([]string(nil), col.FieldPath...),
		})
	}
	if spec.APIVersion == "" {
		spec.APIVersion = "v1"
	}
	if err := c.Register(spec); err != nil {
		return nil, err
	}
	return &spec, nil
}

// Resolve returns a table definition by name.
func (c *Catalog) Resolve(name string) (TableSpec, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	key := normalize(name)
	spec, ok := c.tables[key]
	if !ok {
		if target, aliasOK := c.alias[key]; aliasOK {
			spec, ok = c.tables[target]
		}
		if !ok {
			return TableSpec{}, false
		}
	}
	return cloneSpec(spec), true
}

// List returns all registered tables sorted by name.
func (c *Catalog) List() []TableSpec {
	c.mu.RLock()
	defer c.mu.RUnlock()

	out := make([]TableSpec, 0, len(c.tables))
	for _, spec := range c.tables {
		out = append(out, cloneSpec(spec))
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

func (t TableSpec) Column(name string) (ColumnSpec, bool) {
	for _, col := range t.Columns {
		if strings.EqualFold(col.Name, name) {
			return ColumnSpec{
				Name:      col.Name,
				Type:      col.Type,
				FieldPath: append([]string(nil), col.FieldPath...),
			}, true
		}
	}
	return ColumnSpec{}, false
}

func (t TableSpec) ColumnNames() []string {
	names := make([]string, len(t.Columns))
	for i, col := range t.Columns {
		names[i] = col.Name
	}
	return names
}

func normalize(name string) string {
	return strings.ToLower(name)
}

func cloneSpec(spec TableSpec) TableSpec {
	out := spec
	if len(spec.Pushdown.FieldSelectors) > 0 {
		out.Pushdown.FieldSelectors = make(map[string]string, len(spec.Pushdown.FieldSelectors))
		for key, value := range spec.Pushdown.FieldSelectors {
			out.Pushdown.FieldSelectors[key] = value
		}
	}
	if len(spec.Pushdown.LabelSelector) > 0 {
		out.Pushdown.LabelSelector = append([]string(nil), spec.Pushdown.LabelSelector...)
	}
	out.Columns = make([]ColumnSpec, len(spec.Columns))
	for i, col := range spec.Columns {
		out.Columns[i] = ColumnSpec{
			Name:      col.Name,
			Type:      col.Type,
			FieldPath: append([]string(nil), col.FieldPath...),
		}
	}
	return out
}
