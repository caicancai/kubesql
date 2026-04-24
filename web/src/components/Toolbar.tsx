import type { PresetGroup, PresetSpec } from '../types'

interface Props {
  groups: PresetGroup[]
  onPick: (preset: PresetSpec) => void
}

export function Toolbar({ groups, onPick }: Props) {
  return (
    <div className="editor-toolbar">
      {groups.map((group, gi) => (
        <span className="preset-group" key={group.label}>
          <span className="preset-group-label">{group.label}</span>
          {group.items.map((item) => (
            <button
              key={item.label}
              type="button"
              className={`preset ${item.variant ?? ''}`.trim()}
              title={item.title}
              onClick={() => onPick(item)}
            >
              {item.label}
            </button>
          ))}
          {gi < groups.length - 1 ? <span className="divider" /> : null}
        </span>
      ))}
    </div>
  )
}
