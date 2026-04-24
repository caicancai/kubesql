import { forwardRef, type KeyboardEvent } from 'react'

interface Props {
  value: string
  onChange: (v: string) => void
  onRun: () => void
  disabled: boolean
}

export const Editor = forwardRef<HTMLTextAreaElement, Props>(function Editor(
  { value, onChange, onRun, disabled },
  ref,
) {
  function handleKeyDown(ev: KeyboardEvent<HTMLTextAreaElement>) {
    if ((ev.metaKey || ev.ctrlKey) && ev.key === 'Enter') {
      ev.preventDefault()
      onRun()
    }
  }
  return (
    <>
      <textarea
        ref={ref}
        className="sql"
        spellCheck={false}
        autoComplete="off"
        autoCorrect="off"
        autoCapitalize="off"
        value={value}
        onChange={(e) => onChange(e.target.value)}
        onKeyDown={handleKeyDown}
      />
      <div className="run-row">
        <div className="hint">
          Press <kbd>⌘</kbd>+<kbd>Enter</kbd> (or <kbd>Ctrl</kbd>+<kbd>Enter</kbd>) to run
        </div>
        <button type="button" className="run" onClick={onRun} disabled={disabled}>
          Run query
        </button>
      </div>
    </>
  )
})
