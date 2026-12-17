import { useState } from 'react'
import { ExplorerButton, Icon, Led } from './controls'
import { readTail } from './api'
import type { Archive, Snapshot } from './types'

export function Archives({ archives, select }: { archives: Archive[]; select: (id: string) => void }) {
  return <section className="plate archive">
    <div className="section-head flex items-center justify-between gap-3">
      <h2>Proof archive</h2>
      <span className="mono quiet-text">{archives.length} {archives.length === 1 ? 'package' : 'packages'}</span>
    </div>
    {archives.length === 0 && <div className="empty">No proof packages indexed.</div>}
    {(['ar', 'papers'] as const).map(source => {
      const items = archives.filter(a => a.root_id === source)
      if (!items.length) return null
      return <section key={source} className="collection">
        <h3>{source === 'ar' ? 'Autoresearcher' : 'Formal Math Papers'}</h3>
        {items.map(a => <article key={a.opaque_id} className="archive-entry flex items-center justify-between gap-4">
          <div className="min-w-0">
            <h4 className="mono">{a.title}</h4>
            <p className="flex items-center flex-wrap gap-2">
              <Led tone={a.status === 'hash_mismatch' ? 'rust' : 'green'} />
              {a.status === 'verified' ? 'Verified receipt' : a.status === 'hash_checked' ? 'Specification hashes checked' : 'Hash mismatch'}
              {a.status !== 'hash_mismatch' && <> · {a.challenges} {a.challenges === 1 ? 'challenge' : 'challenges'}</>}
              {a.referee && <> · Referee report · {a.referee.replaceAll('_', ' ').toLowerCase()}</>}
            </p>
            <details><summary className="mono">{source === 'ar' ? 'Challenge.lean' : 'specs.sha256'} · SHA-256</summary>
              <code>{a.sha256}</code>
            </details>
          </div>
          <div className="archive-actions flex flex-wrap items-center gap-2">
            {a.status !== 'hash_mismatch' && <button className="key" onClick={() => select(a.opaque_id)}><Icon name="graph" /> Show graph</button>}
            <ExplorerButton archive={a} />
          </div>
        </article>)}
      </section>
    })}
  </section>
}

function Tail({ address }: { address: string }) {
  const [tail, setTail] = useState<string>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState(false)
  const load = async () => {
    setError(false)
    setBusy(true)
    try { setTail(await readTail(address)) }
    catch { setError(true); setTail(undefined) }
    finally { setBusy(false) }
  }
  return <div className="tail">
    <div className="flex items-center justify-between gap-2">
      <h3 className="mono">{address}</h3>
      <button className="key primary" onClick={load} disabled={busy}><Icon name="retry" />{busy ? 'Reading…' : 'Read tail'}</button>
    </div>
    {error ? <p role="alert">Terminal no longer available. Select a current terminal.</p>
      : tail === undefined ? <p className="quiet-text">Output is read on demand. Up to 200 lines or 16 KiB.</p>
        : <pre tabIndex={0} className="well mono">{tail || 'No output.'}</pre>}
  </div>
}

export function Terminals({ data }: { data: Snapshot }) {
  const [selection, setSelection] = useState<string>()
  const selected = data.terminals.find(t => t.address === selection) ?? data.terminals[0]
  return <section className="plate herdr">
    <div className="section-head flex items-center justify-between gap-2">
      <h2>Herdr terminals</h2>
      <span className="mono quiet-text">Read only</span>
    </div>
    {!data.herdr_ok ? <div className="empty" role="status">Herdr unavailable. Terminal reads are paused.</div>
      : !selected ? <div className="empty">No live terminals in the trusted projects.</div>
        : <div className="terminal-layout">
          <div className="well terminal-list">{data.terminals.map(t =>
            <button key={t.address} className="quiet" aria-pressed={selected.address === t.address} onClick={() => setSelection(t.address)}>
              <span className="mono">{t.address}</span> {t.root}
            </button>)}</div>
          <Tail key={selected.address + selected.root} address={selected.address} />
        </div>}
  </section>
}
