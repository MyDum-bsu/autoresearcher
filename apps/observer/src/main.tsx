import { useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClient, QueryClientProvider, useQueryClient } from '@tanstack/react-query'
import '@fontsource/ibm-plex-sans/latin-400.css'
import '@fontsource/ibm-plex-sans/latin-500.css'
import '@fontsource/ibm-plex-sans/latin-600.css'
import '@fontsource/ibm-plex-mono/latin-400.css'
import '@fontsource/ibm-plex-mono/latin-500.css'
import './style.css'
import { desktop, useObserver } from './api'
import { ConnectionDetails, DragArea, Icon, Led, ResizeHandles, WindowControls } from './controls'
import { Archives, Terminals } from './Collections'
import { Events, isUnread, Summary } from './Events'
import { Graph } from './Graph'

const pages = ['Overview', 'Archive', 'Terminals'] as const
type Page = typeof pages[number]

function locationState() {
  const [tab, id] = location.hash.slice(1).split('/')
  return { page: pages.find(p => p.toLowerCase() === tab) ?? pages[0], id }
}

function go(page: Page, id?: string) {
  const hash = page.toLowerCase() + (id ? '/' + id : '')
  if (location.hash !== '#' + hash) location.hash = hash
  window.scrollTo({ top: 0 })
}

function App() {
  const cache = useQueryClient()
  const [revision, changeServer] = useState(0)
  const [settings, showSettings] = useState(false)
  const [{ page, id }, setLocation] = useState(locationState)
  const { data, isError, state } = useObserver(revision)
  const noReading = data && isUnread(data)
  const archive = data?.archives.find(a => a.opaque_id === id) ?? data?.archives[0]
  const select = (id: string) => go('Overview', id)
  const reconnect = () => {
    showSettings(false)
    cache.clear()
    changeServer(x => x + 1)
  }

  useEffect(() => {
    const update = () => setLocation(locationState())
    const shortcuts = (event: KeyboardEvent) => {
      if (event.altKey && !event.ctrlKey && /^[123]$/.test(event.key) && !document.querySelector('dialog[open]')) {
        event.preventDefault()
        go(pages[Number(event.key) - 1], locationState().id)
      }
    }
    window.addEventListener('hashchange', update)
    window.addEventListener('keydown', shortcuts)
    return () => {
      window.removeEventListener('hashchange', update)
      window.removeEventListener('keydown', shortcuts)
    }
  }, [])

  return <div className={desktop ? 'desktop' : 'browser'}>
    <ResizeHandles />
    <header className="top">
      <div className="masthead">
        <DragArea />
        <nav className="well tabs flex" aria-label="Observer">
          {pages.map((p, i) => <button key={p} className="quiet" aria-current={p === page ? 'page' : undefined}
            aria-keyshortcuts={'Alt+' + (i + 1)} onClick={() => go(p, archive?.opaque_id)}>
            <Icon name={(['graph', 'archive', 'terminal'] as const)[i]} />{p}
          </button>)}
        </nav>
        <button className="quiet connection" aria-label={'Connection settings · ' + state}
          onClick={() => showSettings(true)}>
          <Led tone={state === 'Connected' ? 'green' : 'rust'} />
          <span role="status">{state}</span>
          <Icon name="tune" />
        </button>
        <WindowControls />
      </div>
    </header>
    <main className="desk">
      {data && (data.stale || data.archive_stale || state === 'Reconnecting' || isError) &&
        <div className="warning flex flex-wrap items-center justify-between gap-2" role="status">
          <span>{state === 'Reconnecting' ? 'Reconnecting to event stream. ' : ''}
            {data.stale && 'Stale DB. '}{data.archive_stale && 'Archive refresh failed. '}
            {noReading ? 'Waiting for the first reading.' : 'Showing the last available readings.'}</span>
          <button className="quiet" onClick={() => showSettings(true)}>Connection <Icon name="next" /></button>
        </div>}
      {!data ? <section className="plate empty">
        {isError || state === 'Reconnecting' ? <>
          <h2>Observer unavailable</h2>
          <p>Check the server address and owner access. The event stream is reconnecting.</p>
          <button className="key primary" onClick={() => showSettings(true)}>Connection settings</button>
        </> : <h2>Connecting to the observer…</h2>}
      </section> : page === 'Overview' ? <>
        <Summary data={data} />
        {archive && <Graph key={archive.opaque_id + archive.source_sha256} archive={archive} archives={data.archives} select={select} />}
        <Events data={data} select={select} />
      </> : page === 'Archive' ? <Archives archives={data.archives} select={select} /> : <Terminals data={data} />}
      {data && <footer className="desk-foot flex justify-between items-center flex-wrap gap-2">
        <span>Autoresearcher · Read only</span>
        <button className="quiet" onClick={() => go('Terminals', archive?.opaque_id)}>
          <Led tone={data.herdr_ok ? 'green' : 'idle'} />
          {data.herdr_ok ? 'Herdr · ' + data.terminals.length + (data.terminals.length === 1 ? ' terminal' : ' terminals') : 'Herdr unavailable'}
        </button>
      </footer>}
    </main>
    {settings && <ConnectionDetails state={state} data={data} onClose={() => showSettings(false)} onConnect={reconnect} />}
  </div>
}

const client = new QueryClient({ defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } } })
createRoot(document.getElementById('root')!).render(<QueryClientProvider client={client}><App /></QueryClientProvider>)
