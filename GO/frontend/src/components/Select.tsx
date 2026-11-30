import { useEffect, useRef, useState } from 'react'
import { FaCheck, FaChevronDown } from 'react-icons/fa6'

export interface SelectOption {
  value: string
  label: string
  hint?: string // dòng phụ mờ (vd. địa chỉ mail dưới tên hiển thị)
  muted?: boolean // lựa chọn kiểu "chưa chọn" / "không còn tồn tại"
}

interface SelectProps {
  value: string
  options: SelectOption[]
  onChange: (value: string) => void
  placeholder?: string
  className?: string
}

// Ô chọn tự vẽ thay cho <select> native: danh sách native của WebView2 là
// popup trắng kiểu Windows, lệch hẳn với giao diện tối của app.
export function Select({ value, options, onChange, placeholder = '— Chọn —', className = '' }: SelectProps) {
  const [open, setOpen] = useState(false)
  const [active, setActive] = useState(0)
  const rootRef = useRef<HTMLDivElement>(null)
  const current = options.find((o) => o.value === value)

  useEffect(() => {
    if (!open) return
    const onDown = (e: MouseEvent) => {
      if (!rootRef.current?.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('mousedown', onDown)
    return () => document.removeEventListener('mousedown', onDown)
  }, [open])

  function openList() {
    setActive(Math.max(0, options.findIndex((o) => o.value === value)))
    setOpen(true)
  }

  function pick(v: string) {
    onChange(v)
    setOpen(false)
  }

  function onKeyDown(e: React.KeyboardEvent) {
    if (!open) {
      if (e.key === 'Enter' || e.key === ' ' || e.key === 'ArrowDown') {
        e.preventDefault()
        openList()
      }
      return
    }
    if (e.key === 'Escape') {
      e.preventDefault()
      e.stopPropagation()
      setOpen(false)
    } else if (e.key === 'ArrowDown') {
      e.preventDefault()
      setActive((i) => Math.min(options.length - 1, i + 1))
    } else if (e.key === 'ArrowUp') {
      e.preventDefault()
      setActive((i) => Math.max(0, i - 1))
    } else if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault()
      if (options[active]) pick(options[active].value)
    }
  }

  return (
    <div ref={rootRef} className={`relative ${className}`}>
      <button
        type="button"
        onClick={() => (open ? setOpen(false) : openList())}
        onKeyDown={onKeyDown}
        aria-haspopup="listbox"
        aria-expanded={open}
        className={`flex w-full items-center gap-2 rounded-lg border bg-bg px-2.5 py-1.5 text-left font-mono text-xs transition-colors ${
          open ? 'border-accent' : 'border-border hover:border-accent/60'
        }`}
      >
        <span className={`min-w-0 flex-1 truncate ${current && !current.muted ? 'text-ink' : 'text-muted'}`}>
          {current ? current.label : placeholder}
        </span>
        <FaChevronDown size={10} className={`flex-shrink-0 text-muted transition-transform ${open ? 'rotate-180' : ''}`} />
      </button>
      {open && (
        <ul
          role="listbox"
          className="absolute left-0 right-0 top-[calc(100%+4px)] z-50 max-h-60 overflow-y-auto rounded-lg border border-border bg-panel p-1 shadow-2xl shadow-black/50"
        >
          {options.map((o, i) => {
            const selected = o.value === value
            return (
              <li
                key={o.value}
                role="option"
                aria-selected={selected}
                onMouseEnter={() => setActive(i)}
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => pick(o.value)}
                className={`flex cursor-pointer items-center gap-2 rounded-md px-2.5 py-1.5 font-mono text-xs ${
                  i === active ? 'bg-accent/10' : ''
                } ${selected ? 'text-accent' : o.muted ? 'text-muted' : 'text-ink'}`}
              >
                <span className="min-w-0 flex-1">
                  <span className="block truncate">{o.label}</span>
                  {o.hint && <span className="block truncate text-[10.5px] text-muted">{o.hint}</span>}
                </span>
                {selected && <FaCheck size={10} className="flex-shrink-0" />}
              </li>
            )
          })}
        </ul>
      )}
    </div>
  )
}
