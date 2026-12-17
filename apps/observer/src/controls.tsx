import { useEffect, useRef, useState, type ReactNode } from 'react'
import { getCurrentWindow } from '@tauri-apps/api/window'
import { desktop, getServer, openExplorer, setServer } from './api'
import type { Archive, Snapshot, StreamState } from './types'

const paths = {
  external: 'M12 5H5v14h14v-7M11 13l9-9m-6 0h6v6',
  close: 'M6 6l12 12M6 18 18 6',
  maximize: 'M5 5h14v14H5z',
  restore: 'M8 8h11v11H8zM5 15V5h10',
  minimize: 'M5 16h14',
  next: 'M9 5l7 7-7 7',
  down: 'M5 9l7 7 7-7',
  search: 'M17 10a7 7 0 1 1-14 0 7 7 0 1 1 14 0M15 15l6 6',
  retry: 'M20 11a8 8 0 1 0-2 6M20 4v7h-7',
  back: 'M15 5l-7 7 7 7',
  list: 'M8 6h12M8 12h12M8 18h12M4 6h.1M4 12h.1M4 18h.1',
  graph: 'M4 5h5v5H4zM4 15h5v5H4zM16 10h5v5h-5zM9 7.5h1c3 0 2 5 6 5m-7 5h1c3 0 2-5 6-5',
  archive: 'M3 4h18v5H3zM5 9v11h14V9m-9 4h4',
  terminal: 'M4 6l6 6-6 6m9 0h7',
  tune: 'M4 7h7m5 0h4M4 17h2m5 0h9M11 5h5v4h-5zM6 15h5v4H6z',
  check: 'M4 12l5 5 11-11',
  minus: 'M5 12h14',
  plus: 'M5 12h14M12 5v14',
}

export function Icon({ name }: { name: keyof typeof paths }) {
  return <svg className="icon" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.65" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
    <path d={paths[name]} />
  </svg>
}

export function Led({ tone = 'green' }: { tone?: 'green' | 'rust' | 'idle' }) {
  return <span className={'led ' + tone} aria-hidden="true" />
}

export function Dialog({ title, children, onClose, wide = false }: {
  title: string
  children: ReactNode
  onClose: () => void
  wide?: boolean
}) {
  const ref = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    const element = ref.current!
    element.showModal()
    return () => element.close()
  }, [])
  return <dialog className={'plate modal ' + (wide ? 'wide' : '')} ref={ref}
    aria-label={title} onCancel={onClose}
    onClick={event => {
      if (event.target !== ref.current) return
      const { x, y, right, bottom } = ref.current.getBoundingClientRect()
      if (event.clientX < x || event.clientX > right || event.clientY < y || event.clientY > bottom) onClose()
    }}>
    <div className="section-head flex items-center justify-between gap-2">
      <h2>{title}</h2>
      <button className="quiet square" onClick={onClose} aria-label="Close dialog"><Icon name="close" /></button>
    </div>
    {children}
  </dialog>
}

export function ExplorerButton({ archive }: { archive: Archive }) {
  const [modal, setModal] = useState(false)
  const [pending, setPending] = useState(false)
  const [failed, setFailed] = useState(false)
  if (!archive.has_explorer) return <span className="quiet-text">Explorer unavailable</span>
  const launch = async () => {
    if (!desktop) return setModal(true)
    setPending(true)
    setFailed(false)
    try { await openExplorer(archive.opaque_id) } catch { setFailed(true) }
    finally { setPending(false) }
  }
  return <>
    <button className="key primary" onClick={launch} disabled={pending}>
      {pending ? 'Checking…' : 'Open Explorer'} <Icon name="external" />
    </button>
    {failed && <span role="alert">Explorer could not be verified or opened.</span>}
    {!desktop && modal && <Dialog wide title={archive.title} onClose={() => setModal(false)}>
      <iframe title="Archived Explorer" sandbox="allow-scripts" referrerPolicy="no-referrer"
        src={'/explorers/' + encodeURIComponent(archive.opaque_id) + '/index.html'} />
    </Dialog>}
  </>
}

export function ConnectionDetails({ state, data, onConnect, onClose }: {
  state: StreamState
  data?: Snapshot
  onConnect: () => void
  onClose: () => void
}) {
  const [url, setURL] = useState('')
  const [error, setError] = useState('')
  useEffect(() => { void getServer().then(setURL).catch(() => setError('Server setting unavailable.')) }, [])
  return <Dialog title="Connection" onClose={onClose}>
    <form onSubmit={event => {
      event.preventDefault()
      if (!desktop) return onConnect()
      void setServer(url).then(onConnect).catch(() => setError('Use an HTTPS .ts.net address or HTTP 127.0.0.1 with a port.'))
    }}>
      <label htmlFor="server-url">Observer server</label>
      <input id="server-url" className="well" type="url" value={url} readOnly={!desktop}
        required spellCheck={false} autoComplete="off" onChange={event => setURL(event.target.value)} />
      {error && <p role="alert">{error}</p>}
      <div className="flex items-center justify-between gap-3 flex-wrap">
        <span>Event stream · {state}</span>
        <button className="key primary" type="submit"><Icon name="retry" /> Reconnect</button>
      </div>
    </form>
    <h3>Read-only sources</h3>
    <dl className="db-list">
      {data?.databases.map(db => <div key={db.name}>
        <dt className="mono">{db.name}</dt>
        <dd><Led tone={db.stale ? 'rust' : 'green'} />{db.stale ? 'Stale' : 'Reading'}</dd>
      </div>)}
      {data && data.databases.length === 0 && <p>No telemetry databases configured.</p>}
      <div><dt>Herdr</dt><dd>{data ? data.herdr_ok ? 'Available' : 'Unavailable' : '—'}</dd></div>
      <div><dt>Proof archive</dt><dd>{data ? data.archive_stale ? 'Stale' : data.archives.length + (data.archives.length === 1 ? ' package' : ' packages') : '—'}</dd></div>
    </dl>
    {desktop && <p className="quiet-text">Desktop authentication uses the private observer.token file. Changes to the address last until you quit.</p>}
  </Dialog>
}

const directions = ['North', 'South', 'West', 'East', 'NorthEast', 'SouthEast', 'SouthWest', 'NorthWest'] as const

export function ResizeHandles() {
  if (!desktop) return null
  return directions.map(direction => <div key={direction} className={'edge ' + direction}
    aria-hidden="true" onPointerDown={event => {
      if (event.button !== 0) return
      event.preventDefault()
      void getCurrentWindow().startResizeDragging(direction)
    }} />)
}

export function DragArea() {
  const drag = useRef(false)
  return <div className="brand flex items-center gap-3" onMouseDown={event => {
    // The only maximize gesture handler. No automatic Tauri drag region or
    // second dblclick listener, which would toggle the window twice.
    if (!desktop || event.button !== 0) return
    event.preventDefault()
    drag.current = event.detail !== 2
    if (!drag.current) void getCurrentWindow().toggleMaximize()
  }} onMouseMove={event => {
    // Grabbing the pointer on a stationary press loses the second click on
    // X11. Transfer the gesture to the compositor only after movement.
    if (!drag.current || !(event.buttons & 1)) return
    drag.current = false
    void getCurrentWindow().startDragging()
  }} onMouseUp={() => { drag.current = false }} onMouseLeave={() => { drag.current = false }}>
    <img src="/observer.svg" alt="" width="34" height="34" draggable={false} />
    <h1>Autoresearcher <span>Live Proof Observer</span></h1>
  </div>
}

export function WindowControls() {
  const [maximized, setMaximized] = useState(false)
  useEffect(() => {
    if (!desktop) return
    const win = getCurrentWindow()
    const update = () => { void win.isMaximized().then(setMaximized) }
    update()
    const unsubscribe = win.onResized(update)
    return () => { void unsubscribe.then(remove => remove()) }
  }, [])
  if (!desktop) return null
  const win = getCurrentWindow()
  return <div className="window-actions" role="group" aria-label="Window controls">
    <button aria-label="Minimize" onClick={() => void win.minimize()}><Icon name="minimize" /></button>
    <button aria-label={maximized ? 'Restore' : 'Maximize'} onClick={() => void win.toggleMaximize()}>
      <Icon name={maximized ? 'restore' : 'maximize'} />
    </button>
    <button aria-label="Close" onClick={() => void win.close()}><Icon name="close" /></button>
  </div>
}
