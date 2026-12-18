import { useEffect, useRef } from 'react'
import { ChevronDown } from 'lucide-react'
import { excerpt, outcome, outcomeLabel, paperNames, pretty, range, receiptPassed, reviewLabel, stages, theorem, two, type Run, type WorkEvent } from './model'
import { display } from './safety'
import { useStudy } from './study'
import { Axioms, Raw, StatusMark, Timestamp } from './ui'

function summary(r: Run, index: number) {
  const state = r.stages[index]
  if (state === 'invalid') return 'Check artifact bindings'
  if (state === 'missing') return 'No evidence'
  switch (index) {
    case 0: return state === 'complete' ? 'Statement frozen' : 'Statement not yet frozen'
    case 1: return r.novelty?.verdict === 'NO_PRIOR_ART_FOUND' ? 'No matching result found in the novelty review'
      : pretty(r.novelty?.verdict) || 'Novelty clearance missing'
    case 2:
      if (!r.falsify) return 'Falsification receipt missing'
      if (r.falsify.checked_points == null || r.falsify.counterexamples_found == null) return 'Falsification results incomplete'
      return `${r.falsify.checked_points} cases checked · ${r.falsify.counterexamples_found} counterexamples`
    case 3:
      if (state === 'barrier') return outcome(r, index) === 'exhausted' ? 'Budget exhausted' : 'Barrier documented'
      return state === 'complete' ? 'Main theorem constructed' : 'Target open'
    case 4: return receiptPassed(r) ? 'Kernel and comparator passed · No proof gaps' : 'Verification not established'
    case 5: return r.claims.length ? `${r.claims.length} paper claim${r.claims.length === 1 ? '' : 's'} linked to the proof →` : 'Manuscript not yet bound'
    default: return state === 'partial' && !r.referee_status?.referee_verdict && !r.referee_status?.formalist_verdict
      ? 'Review evidence missing' : reviewLabel(r.referee_status)
  }
}

function Comparison() {
  const { run, lean, jump } = useStudy()
  return <details className="compare">
    <summary>Challenge vs Solution</summary>
    {[run.problem?.challenge_decl, run.problem?.target_decl].map((id, i) => {
      const n = lean.nodes.find(item => item.id === id)
      if (!n) return <p key={i}>{i ? 'Proof target' : 'Challenge'} not indexed.</p>
      return <div key={i}>
        <button className="link" onClick={() => jump(n.id)}>{display(n.file)} · {range(n)}</button>
        <pre>{display(excerpt(lean.sources[n.file], n))}</pre>
      </div>
    })}
  </details>
}
function Progress({ events }: { events: WorkEvent[] }) {
  const { run, lean, read, jump } = useStudy()
  const declarations = events.filter(e => e.declaration)
  const steps = lean.nodes.filter(n => theorem(n) && n.file !== 'Challenge.lean').length
  return <>
    {run.waves_display > 0 && <div>Wave {run.waves_display}{run.meta?.wall_minutes != null && ` · ${run.wall_minutes} min used`}</div>}
    {run.files['04_proof/BARRIER_REPORT.md'] && <button className="link" onClick={() => read('BARRIER_REPORT.md')}>Read the barrier report →</button>}
    {events.some(e => e.kind === 'comparison') && <Comparison />}
    {declarations.length > 0 && <details>
      <summary>Explore solution declarations ({declarations.length})</summary>
      {steps > 0 && <small>{steps} theorems and lemmas</small>}
      {declarations.map(e => <details key={e.declaration}><summary>{display(e.summary)}</summary>
        <pre>{display(e.detail ?? '')}</pre><button className="link" onClick={() => jump(e.declaration!)}>Open Lean</button>
      </details>)}
    </details>}
  </>
}
function Details({ index, events }: { index: number; events: WorkEvent[] }) {
  const { run, inspect, read, jump } = useStudy()
  if (run.stages[index] === 'missing') return <p>No artifacts for this stage yet.</p>
  if (run.stages[index] === 'invalid') return <button className="link" onClick={() => inspect({ tab: 'Verify' })}>Inspect integrity issues →</button>
  switch (index) {
    case 0: return <><p>{display(events.find(e => e.kind === 'problem')?.detail || run.problem?.statement || run.title)}</p>
      {run.problem?.challenge_decl && <button className="link" onClick={() => jump(run.problem!.challenge_decl)}>Frozen statement →</button>}</>
    case 1: return run.novelty ? <Raw label="Search and comparison" value={run.novelty} /> : <p>Prior-art search is incomplete.</p>
    case 2: return <>
      {run.falsify?.self_test_refuted && <p>Negative control refuted.</p>}
      {run.score && <>
        {run.score.sum != null && <p>Admission score: {run.score.sum}/40</p>}
        <p>{run.stages[2] === 'complete' ? 'Admission accepted' : display(pretty(run.score.verdict))}</p>
        <Raw label="Admission scorecard" value={run.score} />
      </>}
      {run.falsify && <Raw label="Falsification receipt" value={run.falsify} />}
    </>
    case 3: return <Progress events={events} />
    case 4: return <>
      <Axioms names={run.audit?.axioms} />
      <button className="link" onClick={() => inspect({ tab: 'Verify' })}>View verification →</button>
    </>
    case 5: return <>
      {run.claims.map(c => <button key={c.tex_label} className="link" onClick={() => inspect({ tab: 'Verify', claimId: c.tex_label, nodeId: c.lean_decl, file: undefined })}>
        {display(c.title)} →
      </button>)}
      {run.files['06_paper/paper.pdf'] && <button className="link" onClick={() => read('paper.pdf')}>Read manuscript →</button>}
    </>
    default: return <>
      {(['FORMALIST_AUDIT.md', 'REFEREE_AUDIT.md', 'DEFENSE_RU.md'] as const).map(file => run.files[`07_referee/${file}`] &&
        <button className="link" key={file} onClick={() => read(file)}>{paperNames[file]} →</button>)}
      <button className="link" onClick={() => inspect({ tab: 'Notes', intent: 'Verdict' })}>Scientific review →</button>
      {run.referee_status && <Raw label="Review verdicts" value={run.referee_status} />}
    </>
  }
}

function StageEvent({ index, events }: { index: number; events: WorkEvent[] }) {
  const { run } = useStudy()
  const state = outcome(run, index)
  const times = [undefined, run.novelty?.checked_at, run.falsify?.executed_at, undefined, run.audit?.timestamp_utc]
  const exception = ['invalid', 'partial', 'barrier'].includes(state)
  const files = Object.entries(run.files).filter(([key]) => key.startsWith(two(index + 1)))
  const threads = new Map<string, WorkEvent[]>()
  for (const event of events) if (event.kind === 'hint' && event.hint_id) {
    if (!threads.has(event.hint_id)) threads.set(event.hint_id, [])
    threads.get(event.hint_id)!.push(event)
  }
  return <details className={`event ${state}`} data-stage={index + 1}>
    <summary>
      <StatusMark state={state} /><strong>{stages[index]}</strong>
      <span className="takeaway">{display(summary(run, index))}{threads.size > 0 && ` · ${threads.size} hint${threads.size === 1 ? '' : 's'}`}</span>
      {exception && <span className="event-state">{outcomeLabel(run, index)}</span>}
      <Timestamp iso={times[index]} /><ChevronDown />
    </summary>
    <div className="event-content">
      <Details index={index} events={events} />
      {Array.from(threads, ([id, records]) => <details key={id}>
        <summary>{display(records.at(-1)!.summary)} · {display(records[0].detail ?? '').slice(0, 100)}</summary>
        {records.map((entry, i) => <div key={i}>{display(entry.summary)} <Timestamp iso={entry.ts_utc} /></div>)}
      </details>)}
      {files.length > 0 && <Raw label="Evidence details" value={Object.fromEntries(files)} />}
    </div>
  </details>
}

export function Worklog({ events, reveal }: { events: WorkEvent[]; reveal?: { stage: number } }) {
  const { run } = useStudy()
  const log = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!reveal) return
    const row = log.current?.querySelector<HTMLDetailsElement>(`[data-stage="${reveal.stage + 1}"]`)
    if (!row) return
    const group = row.closest<HTMLDetailsElement>('.without-evidence')
    if (group) group.open = true
    row.open = true
    row.scrollIntoView({ block: 'start' })
  }, [reveal])
  // Standalone hint records still belong in activity before proof artifacts exist.
  const indices = stages.map((_, i) => i)
  const missing = indices.filter(i => run.stages[i] === 'missing' && !events.some(e => e.stage === i + 1))
  const row = (i: number) => <StageEvent key={i} index={i} events={events.filter(e => e.stage === i + 1)} />
  return <div className="scroll events" ref={log}>
    {indices.filter(i => !missing.includes(i)).reverse().map(row)}
    {events.filter(e => e.kind === 'owner_action').map((e, i) => <div key={i} className="entry row">
      {display(pretty(e.summary))}<span className="grow" /><Timestamp iso={e.ts_utc} />
    </div>)}
    {missing.length > 0 && <details className="without-evidence">
      <summary>{missing.length} stage{missing.length === 1 ? '' : 's'} without evidence</summary>
      {missing.map(row)}
    </details>}
  </div>
}
