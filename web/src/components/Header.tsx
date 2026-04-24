import { endpoint } from '../api'

interface Props {
  health: { ok: boolean | null; detail: string }
}

export function Header({ health }: Props) {
  const cls = health.ok === null ? '' : health.ok ? 'ok' : 'err'
  const text = health.ok === null ? 'checking…' : health.detail
  return (
    <header className="app-header">
      <h1>
        kubesql <span className="subtitle">— SQL for Kubernetes</span>
      </h1>
      <div className={`meta ${cls}`}>
        <span className="dot" />
        <span>{text}</span>
        <span> · </span>
        <span>{endpoint}</span>
      </div>
    </header>
  )
}
