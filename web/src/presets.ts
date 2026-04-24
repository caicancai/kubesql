import type { PresetGroup } from './types'

const REGISTER_CATALOG_PODS = `CREATE TABLE pods (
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
)`

const CREATE_REAL_POD = `CREATE POD sql-created-nginx (
  image  STRING VALUE 'nginx:1.25',
  port   INT    VALUE 80,
  env    MAP    VALUE 'ENV=demo',
  cpu    STRING VALUE '100m',
  memory STRING VALUE '128Mi'
)
SETTINGS (
  namespace = 'default',
  labels = 'app=sql-created-nginx',
  restart_policy = 'Always'
)`

const CREATE_REAL_POD_LEGACY = `CREATE TABLE sql-created-nginx (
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
)`

export const PRESET_GROUPS: PresetGroup[] = [
  {
    label: 'DDL',
    items: [
      {
        label: 'Register catalog (pods)',
        sql: REGISTER_CATALOG_PODS,
        norun: true,
        variant: 'ddl',
        title: 'Register a catalog query table (idempotent)',
      },
      {
        label: 'CREATE POD ⚠',
        sql: CREATE_REAL_POD,
        norun: true,
        variant: 'ddl',
        title: 'Creates a real Pod via new CREATE POD syntax — review the SQL, then click Run.',
      },
      {
        label: 'CREATE TABLE resource=pod (legacy)',
        sql: CREATE_REAL_POD_LEGACY,
        norun: true,
        variant: 'ddl',
        title: 'Legacy DDL shape for creating a real Pod. Kept temporarily for compatibility.',
      },
    ],
  },
  {
    label: 'Catalog meta',
    items: [
      { label: 'SHOW TABLES', sql: 'SHOW TABLES' },
      { label: 'DESCRIBE pods', sql: 'DESCRIBE pods' },
      { label: 'DESCRIBE deployments', sql: 'DESCRIBE deployments' },
      { label: 'DESCRIBE services', sql: 'DESCRIBE services' },
      { label: 'DESCRIBE nodes', sql: 'DESCRIBE nodes' },
      { label: 'DESCRIBE events', sql: 'DESCRIBE events' },
    ],
  },
  {
    label: 'Pods',
    items: [
      {
        label: 'pods in default',
        sql: `SELECT name, namespace, status, node, pod_ip\nFROM pods\nWHERE namespace = 'default'`,
      },
      {
        label: 'labels & annotations',
        sql: `SELECT name, labels, annotations, status\nFROM pods\nWHERE namespace = 'default'`,
      },
      {
        label: 'Running pods',
        sql: `SELECT name, status, namespace\nFROM pods\nWHERE status = 'Running'`,
      },
      {
        label: 'kube-system pods',
        sql: `SELECT name, status, node\nFROM pods\nWHERE namespace = 'kube-system'`,
      },
      {
        label: 'Running AND on node',
        sql: `SELECT name, status, node\nFROM pods\nWHERE status = 'Running' AND namespace = 'default'`,
      },
      {
        label: "labels['app']=...",
        sql: `SELECT name, labels, status\nFROM pods\nWHERE labels['app'] = 'demo-nginx'`,
      },
      {
        label: 'ORDER BY + LIMIT',
        sql: `SELECT name, namespace, status\nFROM pods\nORDER BY name\nLIMIT 10`,
      },
      {
        label: 'by name',
        sql: `SELECT name, status, created_at\nFROM pods\nWHERE name = 'demo-nginx'`,
      },
      {
        label: 'empty result',
        sql: `SELECT * FROM pods WHERE status = 'Pending'`,
      },
      {
        label: 'unknown column (error)',
        sql: `SELECT * FROM pods WHERE foo = 'bar'`,
      },
    ],
  },
  {
    label: 'Workloads',
    items: [
      {
        label: 'deployments',
        sql: `SELECT * FROM deployments WHERE namespace = 'default'`,
      },
      {
        label: 'services',
        sql: `SELECT * FROM services WHERE namespace = 'default'`,
      },
      {
        label: 'nodes',
        sql: `SELECT * FROM nodes`,
      },
      {
        label: 'events',
        sql: `SELECT * FROM events WHERE namespace = 'default'`,
      },
    ],
  },
  {
    label: 'Legacy',
    items: [
      {
        label: 'FROM default',
        sql: `SELECT * FROM default`,
        variant: 'legacy',
        title: 'Old FROM <namespace> syntax, kept for backward compatibility',
      },
    ],
  },
]
