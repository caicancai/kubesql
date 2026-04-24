import type { StatusKind } from '../types'

interface Props {
  text: string
  kind: StatusKind
}

export function StatusBar({ text, kind }: Props) {
  const cls = kind === 'ok' ? 'ok' : kind === 'err' ? 'err' : ''
  return <div className={`status-bar ${cls}`.trim()}>{text}</div>
}
