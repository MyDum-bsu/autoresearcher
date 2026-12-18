import { useRef, useState } from 'react'
import { useData, useLive, useTask } from './live'
import { currentSource, date, documents, isStale, paperNames, paperPath, pretty, runPath, sourcePath, two, type Anchor, type Annotation, type Hint, type Verdict } from './model'
import { display } from './safety'
import { useStudy } from './study'
import { Failure, Pending, Raw, Select } from './ui'

function Lifecycle({ events }: { events: Hint[] }) {
  if (!events.length) return null
  const history = new Map<string, Hint[]>()
  for (const event of events) {
    if (!history.has(event.hint_id)) history.set(event.hint_id, [])
    history.get(event.hint_id)!.push(event)
  }
  return <>
    {Array.from(history, ([id, entries]) => {
      const first = entries[0]
      const last = entries.at(-1)!
      return <article className="entry hint" key={id}>
        <div className="row"><strong>{display(first.actor_login ?? 'Unknown')}</strong><span className="grow" />
          <span className={last.status === 'acknowledged' ? 'ok' : 'muted'}>{last.status}</span></div>
        {first.context && <small>{display(first.context.declaration_id || first.context.anchor || (first.context.stage ? `Stage ${two(first.context.stage)}` : ''))}</small>}
        <p>{display(first.body ?? '')}</p>
        <small>{entries.map(e => `${e.status} ${e.ts_utc.slice(11, 19)}${e.wave ? ` · Wave ${e.wave}` : ''}`).join(' → ')} UTC</small>
      </article>
    }).reverse()}
    <details><summary>Delivery history</summary>
      <pre>{events.map(event => display(JSON.stringify(event))).join('\n')}</pre>
    </details>
  </>
}
function Hints() {
  const { run, caps } = useStudy()
  const { api } = useLive()
  const path = `${runPath(run.id)}/hints`
  const data = useData<Hint[]>(path, 'hints')
  const task = useTask()
  const pending = useRef<{ body: string; idempotency_key: string } | null>(null)
  return <section>
    <h3>Mathematical hints</h3>
    <p>{!caps.hint_writes ? 'This collection is read-only.' : run.running === true
      ? 'Queued for the next proof boundary.' : 'No active proof. Delivery requires a future proof boundary in this run.'}</p>
    <form className="stack" onSubmit={e => {
      e.preventDefault()
      const form = e.currentTarget
      const body = String(new FormData(form).get('body'))
      void task.run(async () => {
        // Reuse the UUID on an uncertain write until the author changes the body.
        if (pending.current?.body !== body) pending.current = { body, idempotency_key: crypto.randomUUID() }
        await api.change(path, pending.current, 'hints')
        pending.current = null
        form.reset()
      })
    }}>
      <textarea name="body" aria-label="Hint" placeholder="Suggest a bound or proof step…" rows={3} required disabled={!caps.hint_writes || task.busy} />
      <button className="key" disabled={!caps.hint_writes || task.busy}>Send hint</button>
      <Failure error={task.error} />
    </form>
    {data.data ? <Lifecycle events={data.data} /> : <Pending {...data} />}
  </section>
}

function Annotations() {
  const { run, lean, node, view, inspect } = useStudy()
  const { api } = useLive()
  const path = `${runPath(run.id)}/annotations`
  const items = useData<Annotation[]>(path, 'annotations')
  const task = useTask()
  const papers = new Map(documents(run).map(paper => [paperPath(paper), paperNames[paper]]))
  const subjects = new Map<string, string>([
    ...lean.nodes.map(n => [`${sourcePath(n.file)}#${n.id}`, n.name] as const),
    ...run.claims.map(c => [`${paperPath('paper.tex')}#${c.tex_label}`, c.title] as const),
  ])
  const options = [...subjects.keys(), ...papers.keys()]
  function bind(anchor: string): Anchor {
    const [path] = anchor.split('#')
    const revision = path.endsWith('.lean') ? currentSource(run, lean, path.slice(path.indexOf('/') + 1)) : run.files[path]
    return { anchor, revision_sha256: revision ?? '' }
  }
  function caption(anchor: string) {
    const [path, name] = anchor.split('#')
    const title = papers.get(path) ?? path.split('/').at(-1)!
    const subject = subjects.get(anchor) ?? name
    return display(subject ? `${title} › ${subject}` : title)
  }
  const [selection, select] = useState(() => view.anchor ?? bind(node ? `${sourcePath(node.file)}#${node.id}` : options[0] ?? ''))
  const active = selection.anchor ? selection : bind(node ? `${sourcePath(node.file)}#${node.id}` : options[0] ?? '')
  const current = bind(active.anchor)
  const stale = !current.revision_sha256 || isStale(run, active) || current.revision_sha256 !== active.revision_sha256
  const [body, edit] = useState('')
  if (active.anchor && !options.includes(active.anchor)) options.unshift(active.anchor)
  return <section>
    <h3>{active.anchor.includes('.lean#') ? 'Notes on this theorem' : 'Notes on this section'}</h3>
    {options.length ? <form className="stack" onSubmit={e => {
      e.preventDefault()
      if (stale || !active.revision_sha256) return
      void task.run(async () => {
        await api.change(path, { ...active, body }, 'annotations')
        edit('')
        inspect({ anchor: undefined })
      })
    }}>
      <Select searchable label="Anchor" value={active.anchor} onChange={value => select(bind(value))}
        options={options.map(value => ({ value, label: caption(value), detail: display(value) }))} />
      <Raw label={stale ? 'Source & provenance' : 'Current revision · Source & provenance'} value={active} />
      {stale && <span className="warn">Stale revision. {current.revision_sha256 && <button type="button" className="link" onClick={() => select(current)}>Use current revision</button>}</span>}
      <textarea name="body" aria-label="Annotation" placeholder="Comment on this revision…" value={body} rows={3}
        autoFocus={Boolean(view.anchor)} onChange={e => edit(e.target.value)} disabled={task.busy} required />
      <button className="key" disabled={task.busy || !active.revision_sha256 || stale}>Add annotation</button>
      <Failure error={task.error} />
    </form> : <p>No source or paper to anchor yet.</p>}
    {items.data ? items.data.toReversed().map(note => <article className="entry annotation" key={note.id}>
      <strong>{caption(note.anchor)}</strong> {isStale(run, note) && <span className="warn">Stale</span>}
      <p>{display(note.body)}</p><small>Reviewer #{note.actor_id} · {date(note.created_at)}</small>
      <Raw label="Source & provenance" value={{ anchor: note.anchor, revision_sha256: note.revision_sha256 }} />
    </article>) : <Pending {...items} />}
  </section>
}
function Review() {
  const { run } = useStudy()
  const { api } = useLive()
  const path = `${runPath(run.id)}/verdicts`
  const items = useData<Verdict[]>(path, 'verdicts')
  const task = useTask()
  const stages = [7,6].filter(n => run.stages[n - 1] === 'complete' && run.fingerprints[n])
  const bind = (stage: number) => ({ stage, fingerprint: run.fingerprints[stage] })
  const [revision, set] = useState(() => bind(stages[0]))
  const [decision, decide] = useState('')
  const stale = !stages.includes(revision.stage) || run.fingerprints[revision.stage] !== revision.fingerprint
  return <section>
    <h3>Scientific review</h3>
    {!stages.length ? <p>Requires a complete stage 06 or 07.</p> : <form className="stack" onSubmit={e => {
      e.preventDefault()
      const form = e.currentTarget
      if (!decision || stale) return
      const fields = Object.fromEntries(new FormData(form))
      void task.run(async () => {
        await api.change(path, { ...revision, decision, ...fields }, 'verdicts')
        decide('')
        form.reset()
      })
    }}>
      <label>Review stage<Select label="Review stage" value={revision.stage} onChange={n => set(bind(n))}
        options={stages.map(value => ({ value, label: `Stage ${two(value)} · ${value === 7 ? 'Referee' : 'Paper'}` }))} /></label>
      {stale && <div className="warn">Revision changed. <button className="link" type="button" onClick={() => set(bind(stages.includes(revision.stage) ? revision.stage : stages[0]))}>Review current revision</button></div>}
      <label>Decision<Select label="Decision" value={decision} placeholder="Select verdict" onChange={decide}
        options={['approve', 'needs_revision', 'reject'].map(value => ({ value, label: pretty(value) }))} /></label>
      <textarea aria-label="Review comments" name="body" placeholder="Review comments" rows={2} />
      <small title="Does not set attested or authorize external publication">Scientific verdict only · Publication locked</small>
      <button className="key" disabled={task.busy || stale || !decision}>Record verdict</button>
      <Failure error={task.error} />
    </form>}
    {items.data ? items.data.toReversed().map(item => <article className="entry verdict" key={item.id}>
      <strong>Stage {two(item.stage)} · {pretty(item.decision)}</strong> {item.superseded && <span className="warn">Superseded</span>}
      {item.body && <p>{display(item.body)}</p>}<small>Reviewer #{item.actor_id} · {date(item.created_at)}</small>
      <Raw label="Source & provenance" value={{ fingerprint: item.fingerprint }} />
    </article>) : <Pending {...items} />}
  </section>
}
export function Notes() {
  const { view: { intent = 'Note' }, inspect } = useStudy()
  // Keep the forms mounted while comparing notes, hints and verdicts.
  return <div className="notes scroll">
    <nav className="modes" aria-label="Collaboration">
      {(['Note', 'Hint', 'Verdict'] as const).map(name => <button key={name} aria-pressed={name === intent} onClick={() => inspect({ intent: name })}>{name}</button>)}
    </nav>
    <div hidden={intent !== 'Note'}><Annotations /></div>
    <div hidden={intent !== 'Hint'}><Hints /></div>
    <div hidden={intent !== 'Verdict'}><Review /></div>
  </div>
}
