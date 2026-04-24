import type { QueryResponse } from '../types'

interface Props {
  state:
    | { kind: 'idle' }
    | { kind: 'loading' }
    | { kind: 'error'; message: string }
    | { kind: 'ok'; response: QueryResponse }
}

export function Results({ state }: Props) {
  if (state.kind === 'idle') return <div className="result" />
  if (state.kind === 'loading') {
    return (
      <div className="result">
        <div className="empty">running…</div>
      </div>
    )
  }
  if (state.kind === 'error') {
    return (
      <div className="result">
        <div className="error-box">{state.message}</div>
      </div>
    )
  }
  const cols = state.response.columns ?? []
  const rows = state.response.rows ?? []
  if (!cols.length && !rows.length) {
    return (
      <div className="result">
        <div className="ok-box">OK</div>
      </div>
    )
  }
  return (
    <div className="result">
      <table className="grid">
        <thead>
          <tr>
            {cols.map((c) => (
              <th key={c}>{c}</th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((row, ri) => (
            <tr key={ri}>
              {row.map((v, ci) => (
                <td key={ci}>{formatCell(v)}</td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
      {rows.length === 0 ? <div className="empty">no rows</div> : null}
    </div>
  )
}

function formatCell(v: unknown): string {
  if (v === null || v === undefined) return ''
  if (typeof v === 'string') return v
  return String(v)
}
