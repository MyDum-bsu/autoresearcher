import { useRef, useState } from 'react'
import { useData, useLive, useTask } from './live'
import { date, documents, isStale, paperPath, pretty, runPath, sourcePath, two, type Anchor, type Annotation, type Hint, type Verdict } from './model'
import { display } from './safety'
import { useStudy } from './study'
import { Failure, Pending, Select } from './ui'

function Lifecycle({ events }: { events: Hint[] }) {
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
        <p>{display(first.body ?? '')}</p>
        <small>{entries.map(e => `${e.status} ${e.ts_utc.slice(11, 19)}${e.wave ? ` · Wave ${e.wave}` : ''}`).join(' → ')} UTC</small>
      </article>
    }).reverse()}
    <details><summary>hints.jsonl · {events.length} events</summary>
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
    <p>{caps.hint_writes ? 'Hints are queued until a proof boundary. Acknowledgment requires a response from the prover.' : 'This collection is read-only.'}</p>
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
  const options = [
    ...lean.nodes.map(n => `${sourcePath(n.file)}#${n.id}`),
    ...documents(run).map(paperPath),
    ...run.claims.map(c => `${paperPath('paper.tex')}#${c.tex_label}`),
  ]
  function bind(anchor: string): Anchor { return { anchor, revision_sha256: run.files[anchor.split('#')[0]] } }
  const [selection, select] = useState(() => view.anchor ?? bind(node ? `${sourcePath(node.file)}#${node.id}` : options[0] ?? ''))
  const active = selection.anchor ? selection : bind(node ? `${sourcePath(node.file)}#${node.id}` : options[0] ?? '')
  const stale = isStale(run, active)
  const [body, edit] = useState('')
  if (active.anchor && !options.includes(active.anchor)) options.unshift(active.anchor)
  const current = bind(active.anchor)
  return <section>
    <h3>Anchored annotations</h3>
    {options.length ? <form className="stack" onSubmit={e => {
      e.preventDefault()
      void task.run(async () => {
        await api.change(path, { ...active, body }, 'annotations')
        edit('')
        inspect({ anchor: undefined })
      })
    }}>
      <label>Anchor<Select label="Anchor" value={active.anchor} onChange={value => select(bind(value))}
        options={options.map(value => ({ value, label: display(value.split('#').at(-1)!) }))} /></label>
      <small>{display(active.anchor)} · {active.revision_sha256?.slice(0, 12)}</small>
      {stale && <span className="warn">Stale revision. {current.revision_sha256 && <button type="button" className="link" onClick={() => select(current)}>Use current revision</button>}</span>}
      <textarea name="body" aria-label="Annotation" placeholder="Comment on this revision…" value={body} rows={3}
        autoFocus={Boolean(view.anchor)} onChange={e => edit(e.target.value)} disabled={task.busy} required />
      <button className="key" disabled={task.busy || !active.revision_sha256 || stale}>Add annotation</button>
      <Failure error={task.error} />
    </form> : <p>No source or paper to anchor yet.</p>}
    {items.data ? items.data.toReversed().map(note => <article className="entry annotation" key={note.id}>
      <strong>{display(note.anchor)}</strong> {isStale(run, note) && <span className="warn">Stale</span>}
      <p>{display(note.body)}</p><small>#{note.actor_id} · {date(note.created_at)} · {note.revision_sha256.slice(0, 12)}</small>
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
    <p>Scientific review verdict — does not set attested or authorize external publication</p>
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
      <button className="key" disabled={task.busy || stale || !decision}>Record verdict</button>
      <Failure error={task.error} />
    </form>}
    {items.data ? items.data.toReversed().map(item => <article className="entry verdict" key={item.id}>
      <strong>Stage {two(item.stage)} · {pretty(item.decision)}</strong> {item.superseded && <span className="warn">Superseded</span>}
      {item.body && <p>{display(item.body)}</p>}<small>#{item.actor_id} · {date(item.created_at)} · {item.fingerprint.slice(0, 12)}</small>
    </article>) : <Pending {...items} />}
  </section>
}
export function Notes() {
  return <div className="notes scroll"><Hints /><Annotations /><Review /></div>
}
