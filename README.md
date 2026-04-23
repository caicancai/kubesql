# kubesql

`kubesql` is a small demo SQL engine for Kubernetes.

It exposes Kubernetes Pods as SQL-readable tables, and it also demonstrates a
DDL-style workflow for creating a real Pod from SQL.

The project intentionally keeps the SQL surface small so the architecture is
easy to understand:

- parse SQL into a small AST;
- resolve SQL tables through an in-memory catalog;
- execute Pod reads through `client-go`;
- optionally create a real Pod through `CREATE TABLE ... SETTINGS (resource = 'pod')`;
- render results through a CLI or a lightweight web UI.

## Features

- Query Pods with SQL:

  ```sql
  SELECT name, namespace, status, node, pod_ip
  FROM pods
  WHERE namespace = 'default'
  ```

- Register a catalog table with `FIELD` mappings:

  ```sql
  CREATE TABLE pods (
    name        STRING FIELD metadata.name,
    namespace   STRING FIELD metadata.namespace,
    labels      MAP    FIELD metadata.labels,
    annotations MAP    FIELD metadata.annotations,
    created_at  TIME   FIELD metadata.creationTimestamp,
    status      STRING FIELD status.phase,
    node        STRING FIELD spec.nodeName,
    pod_ip      STRING FIELD status.podIP
  )
  SETTINGS (
    resource = 'pods',
    api_version = 'v1',
    namespace_scoped = true
  );
  ```

- Create a real Kubernetes Pod with SQL DDL:

  ```sql
  CREATE TABLE sql-created-nginx (
    image  STRING VALUE 'nginx:1.25',
    port   INT    VALUE 80,
    env    MAP    VALUE 'ENV=demo',
    cpu    STRING VALUE '100m',
    memory STRING VALUE '128Mi'
  )
  SETTINGS (
    resource = 'pod',
    namespace = 'default',
    labels = 'app=sql-created-nginx',
    restart_policy = 'Always'
  );
  ```

- Backward-compatible namespace query mode:

  ```sql
  SELECT name, status FROM default WHERE status = 'Running'
  ```

- Web UI at `http://127.0.0.1:18080/`.
- CLI over HTTP with `kubesql query`.

## Requirements

- Go 1.24+
- A reachable Kubernetes cluster
- A valid kubeconfig, or in-cluster Kubernetes credentials

`kubesql` loads Kubernetes credentials in this order:

1. in-cluster config;
2. `$KUBECONFIG`;
3. `$HOME/.kube/config`.

## Quick Start

Build the binary:

```bash
go build -o bin/kubesql .
```

Start the server:

```bash
./bin/kubesql server --addr 127.0.0.1:18080
```

Open the web UI:

```bash
open http://127.0.0.1:18080/
```

Or run a query from the CLI:

```bash
./bin/kubesql query \
  "SELECT name, namespace, status FROM pods WHERE namespace = 'default'" \
  --server http://127.0.0.1:18080
```

Health check:

```bash
curl -sS http://127.0.0.1:18080/healthz
```

Expected response:

```text
ok
```

## SQL Semantics

### SELECT

Supported shape:

```sql
SELECT (* | column_list)
FROM table_or_namespace
[WHERE column = 'string']
```

Examples:

```sql
SELECT * FROM pods WHERE namespace = 'default';
SELECT name, status FROM pods WHERE status = 'Running';
SELECT name, status FROM default WHERE status = 'Running';
```

`FROM pods` resolves through the catalog. `FROM default` is a legacy shortcut
that treats `default` as a Kubernetes namespace and lists Pods in that
namespace.

Only one equality predicate is supported today. The right-hand side must be a
single-quoted string.

### Catalog DDL: `resource = 'pods'`

`CREATE TABLE ... SETTINGS (resource = 'pods')` registers a SQL table backed by
the Kubernetes Pods resource.

In this mode:

- the table name is a SQL catalog table name;
- each column has a `FIELD` path;
- `FIELD` means read-side projection path on the Kubernetes object;
- no Kubernetes object is created.

Example:

```sql
CREATE TABLE pods_v2 (
  name      STRING FIELD metadata.name,
  namespace STRING FIELD metadata.namespace,
  status    STRING FIELD status.phase
)
SETTINGS (
  resource = 'pods',
  api_version = 'v1',
  namespace_scoped = true
);
```

Then query it:

```sql
SELECT name, status FROM pods_v2 WHERE namespace = 'default';
```

The catalog is in memory. Custom table registrations are lost when the server
restarts.

### Pod Creation DDL: `resource = 'pod'`

`CREATE TABLE ... SETTINGS (resource = 'pod')` creates a real Kubernetes Pod.

In this mode:

- the table name is the Pod name (`metadata.name`);
- `namespace` in `SETTINGS` controls `metadata.namespace`;
- `labels` and `annotations` in `SETTINGS` populate metadata;
- columns with `VALUE` populate the first container spec.

Example:

```sql
CREATE TABLE sql-created-nginx (
  image  STRING VALUE 'nginx:1.25',
  port   INT    VALUE 80,
  env    MAP    VALUE 'ENV=demo',
  cpu    STRING VALUE '100m',
  memory STRING VALUE '128Mi'
)
SETTINGS (
  resource = 'pod',
  namespace = 'default',
  labels = 'app=sql-created-nginx',
  restart_policy = 'Always'
);
```

Verify with SQL:

```sql
SELECT name, status
FROM default
WHERE name = 'sql-created-nginx';
```

Or verify with `kubectl`:

```bash
kubectl get pod sql-created-nginx -n default -o wide
```

Clean up:

```bash
kubectl delete pod sql-created-nginx -n default
```

## API

### `GET /healthz`

Returns:

```text
ok
```

### `POST /query`

Request:

```json
{
  "sql": "SELECT name, status FROM pods WHERE namespace = 'default'"
}
```

Successful response:

```json
{
  "columns": ["name", "status"],
  "rows": [
    ["demo-nginx", "Running"]
  ]
}
```

Error response:

```json
{
  "error": "parse error: expected string literal after '=' in WHERE, got \"Running\""
}
```

## Project Layout

```text
.
├── main.go                  # CLI entrypoint: server/query commands
├── internal/sql             # SQL AST and handwritten parser
├── internal/catalog         # In-memory catalog and built-in Pod table
├── internal/k8s             # Kubernetes executor and Pod projection/create logic
├── internal/server          # HTTP API and static web UI routing
├── internal/client          # CLI HTTP client
├── internal/output          # CLI table renderer
└── web/index.html           # Zero-dependency browser UI
```

## Development

Run tests:

```bash
go test ./...
```

Build all packages:

```bash
go build ./...
```

Run `go vet`:

```bash
go vet ./...
```

Build the CLI binary:

```bash
go build -o bin/kubesql .
```

## Current Limitations

- Only `SELECT`, `CREATE TABLE`, and a tiny expression subset are supported.
- `WHERE` supports only one equality predicate: `column = 'string'`.
- No `AND`, `OR`, `IN`, `LIKE`, `ORDER BY`, `LIMIT`, joins, or subqueries yet.
- `labels` and `annotations` are rendered as sorted `k=v,k2=v2` strings, not as
  structured SQL map values.
- Catalog registrations are in memory and are not persisted.
- Pod creation supports only a single container.
- Pod creation supports only a small set of input columns: `image`, `port`,
  `env`, `cpu`, and `memory`.
- No `DROP TABLE`, `DELETE`, `ALTER`, or update semantics are implemented.

These limits are deliberate for the demo. The code is structured so future
work can add richer predicates, selector pushdown, persistent catalog storage,
and more Kubernetes resource types.

## References

- Kubernetes client-go: https://pkg.go.dev/k8s.io/client-go
- Kubernetes label selectors: https://kubernetes.io/docs/concepts/overview/working-with-objects/labels/
- Kubernetes field selectors: https://kubernetes.io/docs/concepts/overview/working-with-objects/field-selectors/
- Steampipe Kubernetes plugin: https://hub.steampipe.io/plugins/turbot/kubernetes
