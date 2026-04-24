import { useState } from 'react'
import type { ColumnInfo, TableInfo } from '../types'
import { describeTable } from '../api'

interface Props {
  tables: TableInfo[]
  available: boolean
  onRefresh: () => void
  onInsertSelect: (table: string) => void
  onInsertColumn: (column: string) => void
}

export function Sidebar({ tables, available, onRefresh, onInsertSelect, onInsertColumn }: Props) {
  return (
    <aside className="sidebar">
      <div className="sidebar-title">
        <span>Catalog</span>
        <button type="button" onClick={onRefresh} title="Re-run SHOW TABLES">
          refresh
        </button>
      </div>
      {available ? (
        tables.length > 0 ? (
          <ul style={{ listStyle: 'none', margin: 0, padding: 0 }}>
            {tables.map((t) => (
              <TableRow
                key={t.table}
                table={t}
                onInsertSelect={onInsertSelect}
                onInsertColumn={onInsertColumn}
              />
            ))}
          </ul>
        ) : (
          <div className="sidebar-note">SHOW TABLES returned no rows.</div>
        )
      ) : (
        <div className="sidebar-note">
          Catalog unavailable — backend unreachable or <code>SHOW TABLES</code> not supported yet.
        </div>
      )}
    </aside>
  )
}

interface RowProps {
  table: TableInfo
  onInsertSelect: (table: string) => void
  onInsertColumn: (column: string) => void
}

function TableRow({ table, onInsertSelect, onInsertColumn }: RowProps) {
  const [expanded, setExpanded] = useState(false)
  const [columns, setColumns] = useState<ColumnInfo[] | null>(null)
  const [loading, setLoading] = useState(false)

  async function toggle() {
    if (!expanded && columns === null) {
      setLoading(true)
      try {
        setColumns(await describeTable(table.table))
      } finally {
        setLoading(false)
      }
    }
    setExpanded(!expanded)
  }

  return (
    <li className="table-entry">
      <div className="table-header">
        <span
          className="name"
          onClick={(e) => {
            if (e.shiftKey) onInsertSelect(table.table)
            else toggle()
          }}
          title={`${table.resource} · ${table.apiVersion}${
            table.namespaceScoped ? ' · namespaced' : ' · cluster'
          }\n(click = expand, shift+click = insert SELECT)`}
        >
          {expanded ? '▾' : '▸'} {table.table}
        </span>
        <span className="meta">{table.namespaceScoped ? 'ns' : 'cluster'}</span>
      </div>
      {expanded ? (
        loading ? (
          <ul className="table-columns">
            <li>loading…</li>
          </ul>
        ) : columns && columns.length > 0 ? (
          <ul className="table-columns">
            {columns.map((c) => (
              <li
                key={c.column}
                title={`${c.fieldPath} — click to insert`}
                onClick={() => onInsertColumn(c.column)}
              >
                {c.column}
                <span className="ctype">{c.type}</span>
              </li>
            ))}
          </ul>
        ) : (
          <ul className="table-columns">
            <li>(no columns)</li>
          </ul>
        )
      ) : null}
    </li>
  )
}
