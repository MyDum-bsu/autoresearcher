import { useEffect, useRef, type ButtonHTMLAttributes, type ReactNode } from 'react'
import { X } from 'lucide-react'
import { display } from './safety'

export function Brand() {
  return <strong className="brand"><svg viewBox="0 0 32 32" width="25" height="25" fill="none" stroke="currentColor" strokeWidth="2" strokeLinejoin="round" aria-hidden="true">
    <path d="M2 25 15 3h5L7 25zM12 25l9-14 9 14H16l3-5h4l-2-3-5 8M2 29h28" />
  </svg>Research Studio</strong>
}
export function Icon({ label, className = '', ...props }: ButtonHTMLAttributes<HTMLButtonElement> & { label: string }) {
  return <button type="button" className={`icon ${className}`} title={label} aria-label={label} {...props} />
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
