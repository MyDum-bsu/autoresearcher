import { useEffect, useId, useLayoutEffect, useRef, useState, type ButtonHTMLAttributes, type KeyboardEvent, type ReactNode } from 'react'
import { Check, ChevronDown, X } from 'lucide-react'
import { display } from './safety'

export function Brand({ dragRegion }: { dragRegion?: 'true' }) {
  return <strong className="brand" data-tauri-drag-region={dragRegion}><svg viewBox="0 0 32 32" width="25" height="25" fill="none" stroke="currentColor" strokeWidth="2" strokeLinejoin="round" aria-hidden="true">
    <path d="M2 25 15 3h5L7 25zM12 25l9-14 9 14H16l3-5h4l-2-3-5 8M2 29h28" />
  </svg>Research Studio</strong>
}
export function Icon({ label, className = '', ...props }: ButtonHTMLAttributes<HTMLButtonElement> & { label: string }) {
  return <button type="button" className={`icon ${className}`} title={label} aria-label={label} {...props} />
}
type SelectProps<T> = {
  label: string; value: T; options: readonly { value: T; label: string }[]; onChange: (value: T) => void
  placeholder?: string; disabled?: boolean
}

function positionMenu(button: HTMLButtonElement, list: HTMLSpanElement) {
  const rect = button.getBoundingClientRect()
  const below = innerHeight - rect.bottom - 12, above = rect.top - 12
  const up = below < Math.min(list.scrollHeight + 2, 260) && above > below
  const width = Math.min(innerWidth - 16, Math.max(rect.width, 168, Math.min(380, list.scrollWidth + 18)))
  Object.assign(list.style, {
    width: `${width}px`, left: `${Math.max(8, Math.min(rect.left, innerWidth - width - 8))}px`,
    [up ? 'bottom' : 'top']: `${(up ? innerHeight - rect.top : rect.bottom) + 4}px`,
    maxHeight: `${Math.min(260, up ? above : below)}px`,
  })
  return rect
}

// Keep focus on the trigger, including inside native modal dialogs. A fixed
// popup escapes the scrolling inspector without portaling outside the dialog.
export function Select<T extends string | number>({ label, value, options, onChange, placeholder, disabled }: SelectProps<T>) {
  const id = useId()
  const trigger = useRef<HTMLButtonElement>(null)
  const menu = useRef<HTMLSpanElement>(null)
  const [cursor, move] = useState<number | null>(null)
  const selected = options.findIndex(o => o.value === value)
  const active = cursor === null ? -1 : Math.min(cursor, options.length - 1)
  const open = active >= 0 && !disabled
  function pick(index: number) {
    move(null)
    trigger.current?.focus({ preventScroll: true })
    if (options[index]) onChange(options[index].value)
  }
  function keyDown(e: KeyboardEvent<HTMLButtonElement>) {
    const key = e.key
    if (key === 'Tab') { move(null); return }
    if (key === 'Escape' && !open) return
    if (!['ArrowDown','ArrowUp','Enter',' ','Escape','Home','End'].includes(key)) return
    e.preventDefault()
    e.stopPropagation()
    if (key === 'Escape') return move(null)
    if (key === 'Enter' || key === ' ') return open ? pick(active) : move(Math.max(0, selected))
    if (key === 'Home') return move(0)
    if (key === 'End') return move(options.length - 1)
    const start = open ? active : selected
    move(start < 0 ? (key === 'ArrowUp' ? options.length - 1 : 0)
      : (start + (key === 'ArrowUp' ? -1 : 1) + options.length) % options.length)
  }
  useLayoutEffect(() => {
    const button = trigger.current, list = menu.current
    if (!open || !button || !list) return
    const rect = positionMenu(button, list)
    const close = () => move(null)
    const outside = (e: Event) => {
      if (e.target instanceof Node && !button.contains(e.target) && !list.contains(e.target)) close()
    }
    // Focus may have already scrolled the control into view while a scroll
    // notification is queued. Dismiss only if the anchor actually moved.
    const moved = () => {
      const now = button.getBoundingClientRect()
      if (Math.abs(now.top - rect.top) > 1 || Math.abs(now.left - rect.left) > 1) close()
    }
    window.addEventListener('resize', close)
    document.addEventListener('scroll', moved, true)
    document.addEventListener('pointerdown', outside, true)
    document.addEventListener('focusin', outside, true)
    return () => {
      window.removeEventListener('resize', close)
      document.removeEventListener('scroll', moved, true)
      document.removeEventListener('pointerdown', outside, true)
      document.removeEventListener('focusin', outside, true)
    }
  }, [open])
  useLayoutEffect(() => {
    const list = menu.current, item = list?.children[active] as HTMLElement | undefined
    if (!list || !item) return
    if (item.offsetTop < list.scrollTop) list.scrollTop = item.offsetTop
    else if (item.offsetTop + item.offsetHeight > list.scrollTop + list.clientHeight) list.scrollTop = item.offsetTop + item.offsetHeight - list.clientHeight
  }, [active, open])
  return <span className="picker">
    <button ref={trigger} type="button" role="combobox" aria-label={label} aria-haspopup="listbox" aria-expanded={open}
      aria-controls={open ? id : undefined} aria-activedescendant={open ? `${id}-${active}` : undefined}
      disabled={disabled || !options.length} onClick={e => {
        e.currentTarget.focus({ preventScroll: true })
        move(open ? null : Math.max(0, selected))
      }} onKeyDown={keyDown}>
      <span>{options[selected]?.label ?? placeholder}</span><ChevronDown />
    </button>
    {open && <span id={id} ref={menu} role="listbox" aria-label={label} className="picker-menu scroll" onMouseDown={e => e.preventDefault()}>
      {options.map((option, index) => <span id={`${id}-${index}`} key={index} role="option" aria-selected={index === selected}
        data-active={index === active} onPointerMove={e => { if (e.pointerType === 'mouse') move(index) }} onClick={e => { e.preventDefault(); pick(index) }}>
        <span>{option.label}</span>{index === selected && <Check />}
      </span>)}
    </span>}
  </span>
}

export function Failure({ error, retry }: { error?: string; retry?: () => void }) {
  if (!error) return null
  return <div className="error" role="alert">{error} {retry && <button type="button" onClick={retry}>Retry</button>}</div>
}
export function Pending({ error, retry }: { error?: string; retry?: () => void }) {
  return <div className="empty">{error ? <Failure error={error} retry={retry} /> : <span role="status">Loading…</span>}</div>
}
export function Raw({ label, value }: { label: string; value: unknown }) {
  return <details><summary>{label}</summary><pre>{display(JSON.stringify(value, null, 2))}</pre></details>
}
export function Panel({ compact, children, close, title }: { compact: boolean; children: ReactNode; close: () => void; title: string }) {
  if (compact) return <Dialog className="drawer" title={title} close={close}>{children}</Dialog>
  return children
}
export function Dialog({ title, close, children, className = '' }: {
  title: string; close: () => void; children: ReactNode; className?: string
}) {
  const ref = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    const el = ref.current!
    el.showModal()
    el.querySelector<HTMLElement>('[data-focus]')?.focus()
    return () => el.close()
  }, [])
  return <dialog ref={ref} aria-label={title} className={className} onCancel={close}
    onClick={event => { if (event.target === event.currentTarget) close() }}>
    <section>
      <header className="bar"><h2>{title}</h2><span className="grow" /><Icon label="Close" onClick={close}><X /></Icon></header>
      <div className="dialog-body scroll">{children}</div>
    </section>
  </dialog>
}
