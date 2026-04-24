import { useCallback, useEffect, useRef, useState } from 'react'
import { Editor } from './components/Editor'
import { Header } from './components/Header'
import { Results } from './components/Results'
import { Sidebar } from './components/Sidebar'
import { StatusBar } from './components/StatusBar'
import { Toolbar } from './components/Toolbar'
import { PRESET_GROUPS } from './presets'
import { checkHealth, endpoint, loadTables, runQuery } from './api'
import type { PresetSpec, QueryResponse, StatusKind, TableInfo } from './types'

const DEFAULT_SQL = `SELECT name, namespace, status, node, pod_ip FROM pods WHERE namespace = 'default'`

type ResultState =
  | { kind: 'idle' }
  | { kind: 'loading' }
  | { kind: 'error'; message: string }
  | { kind: 'ok'; response: QueryResponse }

export function App() {
  const [sql, setSql] = useState(DEFAULT_SQL)
  const [result, setResult] = useState<ResultState>({ kind: 'idle' })
  const [status, setStatus] = useState<{ text: string; kind: StatusKind }>({
    text: '',
    kind: 'info',
  })
  const [health, setHealth] = useState<{ ok: boolean | null; detail: string }>({
    ok: null,
    detail: 'checking…',
  })
  const [tables, setTables] = useState<TableInfo[]>([])
  const [catalogAvailable, setCatalogAvailable] = useState<boolean>(false)
  const [busy, setBusy] = useState(false)
  const editorRef = useRef<HTMLTextAreaElement>(null)

  const refreshCatalog = useCallback(async () => {
    try {
      const rows = await loadTables()
      setTables(rows)
      setCatalogAvailable(rows.length > 0)
    } catch {
      setCatalogAvailable(false)
    }
  }, [])

  const run = useCallback(
    async (override?: string) => {
      const text = (override ?? sql).trim()
      if (!text) {
        setStatus({ text: 'enter a SQL statement', kind: 'err' })
        return
      }
      setBusy(true)
      setResult({ kind: 'loading' })
      setStatus({ text: 'running…', kind: 'info' })
      try {
        const { response, httpStatus, elapsedMs } = await runQuery(text)
        if (response.error) {
          setResult({ kind: 'error', message: response.error })
          setStatus({
            text: `HTTP ${httpStatus} · error (${elapsedMs} ms)`,
            kind: 'err',
          })
          return
        }
        setResult({ kind: 'ok', response })
        setStatus({ text: formatStatus(text, response, elapsedMs), kind: 'ok' })
      } catch (e) {
        const msg = (e as Error).message
        setResult({
          kind: 'error',
          message: `${msg}\n\nIf this is CORS, either serve this page from ${endpoint} or enable proxying.`,
        })
        setStatus({ text: `network error: ${msg}`, kind: 'err' })
      } finally {
        setBusy(false)
      }
    },
    [sql],
  )

  useEffect(() => {
    void (async () => {
      const h = await checkHealth()
      setHealth({ ok: h.ok, detail: h.detail })
      if (h.ok) {
        await refreshCatalog()
        await run(DEFAULT_SQL)
      }
    })()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  function handlePreset(preset: PresetSpec) {
    setSql(preset.sql)
    editorRef.current?.focus()
    if (preset.norun) {
      setStatus({
        text: 'preset loaded — review the SQL, then click Run',
        kind: 'ok',
      })
      setResult({ kind: 'idle' })
      return
    }
    void run(preset.sql)
  }

  function insertSelect(table: string) {
    const text = `SELECT * FROM ${table}`
    setSql(text)
    void run(text)
  }

  function insertColumn(column: string) {
    setSql((prev) => insertAtSelect(prev, column))
    editorRef.current?.focus()
  }

  return (
    <div className="app">
      <Header health={health} />
      <div className="app-body">
        <Sidebar
          tables={tables}
          available={catalogAvailable}
          onRefresh={refreshCatalog}
          onInsertSelect={insertSelect}
          onInsertColumn={insertColumn}
        />
        <main className="main">
          <div className="editor-card">
            <Toolbar groups={PRESET_GROUPS} onPick={handlePreset} />
            <Editor
              ref={editorRef}
              value={sql}
              onChange={setSql}
              onRun={() => run()}
              disabled={busy}
            />
          </div>
          <StatusBar text={status.text} kind={status.kind} />
          <Results state={result} />
        </main>
      </div>
      <footer className="app-footer">
        Backend: <code>{endpoint}</code> · Supported DDL:{' '}
        <code>CREATE TABLE &lt;t&gt; (…) SETTINGS (resource='pods', …)</code> ·{' '}
        <code>CREATE POD &lt;name&gt; (…) SETTINGS (…)</code> · Queries:{' '}
        <code>SELECT … FROM &lt;table&gt; [WHERE col='v' AND …] [ORDER BY col] [LIMIT N]</code>
      </footer>
    </div>
  )
}

function formatStatus(sql: string, response: QueryResponse, elapsedMs: number): string {
  const rows = response.rows ?? []
  const trimmed = sql.trim().toLowerCase()
  if (/^create\s+pod\b/.test(trimmed)) {
    return `pod created · ${elapsedMs} ms`
  }
  if (/^create\s+table\b/.test(trimmed)) {
    const verb = String(rows[0]?.[0] ?? '')
    if (verb === 'created') return `pod created · ${elapsedMs} ms`
    if (verb === 'registered') return `catalog table registered · ${elapsedMs} ms`
    return `DDL OK · ${elapsedMs} ms`
  }
  if (/^show\s+tables\b/.test(trimmed)) {
    return `${rows.length} table${rows.length === 1 ? '' : 's'} · ${elapsedMs} ms`
  }
  if (/^describe\b/.test(trimmed)) {
    return `${rows.length} column${rows.length === 1 ? '' : 's'} · ${elapsedMs} ms`
  }
  return `${rows.length} row${rows.length === 1 ? '' : 's'} · ${elapsedMs} ms`
}

function insertAtSelect(prev: string, column: string): string {
  const match = prev.match(/^(\s*SELECT\s+)(\*|[^\n]+?)(\s+FROM\b)/i)
  if (!match) return prev
  const [, head, cols, tail] = match
  if (cols.trim() === '*') {
    return prev.replace(match[0], `${head}${column}${tail}`)
  }
  const parts = cols.split(',').map((s) => s.trim()).filter(Boolean)
  if (parts.includes(column)) return prev
  const next = `${head}${[...parts, column].join(', ')}${tail}`
  return prev.replace(match[0], next)
}
