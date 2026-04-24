export interface QueryResponse {
  columns?: string[] | null
  rows?: unknown[][] | null
  error?: string
}

export interface TableInfo {
  table: string
  resource: string
  apiVersion: string
  namespaceScoped: boolean
}

export interface ColumnInfo {
  column: string
  type: string
  fieldPath: string
  resource: string
}

export type StatusKind = 'ok' | 'err' | 'info'

export interface PresetSpec {
  label: string
  sql: string
  norun?: boolean
  title?: string
  variant?: 'default' | 'ddl' | 'legacy'
}

export interface PresetGroup {
  label: string
  items: PresetSpec[]
}
