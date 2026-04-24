import type { ColumnInfo, QueryResponse, TableInfo } from './types'

function resolveEndpoint(): string {
  const params = new URLSearchParams(window.location.search)
  const override = params.get('api')
  if (override) return override
  const { protocol, host } = window.location
  if (protocol === 'http:' || protocol === 'https:') {
    return `${protocol}//${host}`
  }
  return 'http://127.0.0.1:18080'
}

export const endpoint = resolveEndpoint()

export async function checkHealth(): Promise<{ ok: boolean; detail: string }> {
  try {
    const r = await fetch(`${endpoint}/healthz`, { method: 'GET' })
    const body = (await r.text()).trim()
    if (r.ok && body === 'ok') return { ok: true, detail: 'backend ok' }
    return { ok: false, detail: `backend HTTP ${r.status}` }
  } catch (e) {
    return { ok: false, detail: `backend unreachable: ${(e as Error).message}` }
  }
}

export async function runQuery(sql: string): Promise<{ response: QueryResponse; httpStatus: number; elapsedMs: number }> {
  const t0 = performance.now()
  const r = await fetch(`${endpoint}/query`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ sql }),
  })
  const elapsedMs = Math.round(performance.now() - t0)
  let response: QueryResponse
  try {
    response = (await r.json()) as QueryResponse
  } catch {
    response = { error: `invalid JSON from ${endpoint}/query` }
  }
  return { response, httpStatus: r.status, elapsedMs }
}

export async function loadTables(): Promise<TableInfo[]> {
  const { response } = await runQuery('SHOW TABLES')
  if (response.error || !response.rows) return []
  return response.rows.map((row) => ({
    table: String(row[0] ?? ''),
    resource: String(row[1] ?? ''),
    apiVersion: String(row[2] ?? ''),
    namespaceScoped: String(row[3] ?? '').toLowerCase() === 'true',
  }))
}

export async function describeTable(table: string): Promise<ColumnInfo[]> {
  const { response } = await runQuery(`DESCRIBE ${table}`)
  if (response.error || !response.rows) return []
  return response.rows.map((row) => ({
    column: String(row[0] ?? ''),
    type: String(row[1] ?? ''),
    fieldPath: String(row[2] ?? ''),
    resource: String(row[3] ?? ''),
  }))
}
