import { useEffect, useRef } from 'react'
import { BookOpenCheck, ChevronDown, CodeXml, FileCheck, FileInput, FlaskConical, ScanSearch, ShieldCheck } from 'lucide-react'
import { excerpt, pretty, range, stageLabel, stages, theorem, two, type Run, type WorkEvent } from './model'
import { display } from './safety'
import { useStudy } from './study'
import { Raw } from './ui'

const icons = [FileInput, ScanSearch, FlaskConical, CodeXml, ShieldCheck, FileCheck, BookOpenCheck]
function summary(r: Run, index: number, count: number) {
  const state = r.stages[index]
  if (state === 'invalid') return 'Artifact integrity conflict'
  if (state === 'missing') return 'Awaiting evidence'
  switch (index) {
    case 0: return state === 'complete' ? 'Statement frozen' : 'Intake incomplete'
    case 1: return pretty(r.novelty?.verdict) || 'Search incomplete'
    case 2:
      if (!r.falsify) return 'Stage 03 partial · awaiting falsification receipt'
      if (state === 'complete') return `Admitted · ${r.falsify.checked_points} test points · ${r.score?.sum}/40`
      return r.falsify.counterexamples_found ? `${r.falsify.counterexamples_found} counterexamples` : pretty(r.score?.verdict) || 'Awaiting admission'
    case 3:
      if (state === 'barrier') {
        const reason = r.files['04_proof/BARRIER_REPORT.md'] || r.meta?.status === 'barrier_documented' ? 'Barrier documented' : 'Budget exhausted'
        return r.budget_cap.max_waves ? `${reason} · ${r.waves_display}/${r.budget_cap.max_waves} waves` : reason
      }
      if (state === 'complete') return count ? `${count} theorems and lemmas in Lean` : 'Proof target reached'
      return r.running ? 'Proof in progress' : 'Target open'
    case 4: return state === 'complete' ? `Kernel verified · ${r.audit?.sorry_count} sorry` : 'Not verified'
    case 5: return r.claims.length ? `${r.claims.length} claims mapped` : 'Manuscript in preparation'
    default: return pretty(r.referee?.verdict) || 'Review pending'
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
  const hints = events.filter(e => e.kind === 'hint')
  return <>
    <div>{run.waves_display > 0 && `Wave ${run.waves_display} · `}{Object.keys(lean.sources).filter(f => f !== 'Challenge.lean').length} solution files</div>
    {run.files['04_proof/BARRIER_REPORT.md'] && <button className="link" onClick={() => read('BARRIER_REPORT.md')}>Read the barrier report</button>}
    {events.some(e => e.kind === 'comparison') && <Comparison />}
    {declarations.length > 0 && <details>
      <summary>Proof steps · {declarations.length}</summary>
      {declarations.map(e => <details key={e.declaration}><summary>{display(e.summary)}</summary>
        <pre>{display(e.detail ?? '')}</pre><button className="link" onClick={() => jump(e.declaration!)}>Open Lean</button>
      </details>)}
    </details>}
    {hints.map((h, i) => <div key={i} className="entry">
      <strong>{display(h.summary)}</strong> · <code>{h.hint_id?.slice(0, 10)}</code> · {h.ts_utc}{h.wave && ` · Wave ${h.wave}`}
      {h.detail && <p>{display(h.detail)}</p>}
    </div>)}
  </>
}
function Details({ index, events }: { index: number; events: WorkEvent[] }) {
  const { run, inspect, read, jump } = useStudy()
  if (run.stages[index] === 'missing') return <p>No artifacts for this stage yet.</p>
  if (run.stages[index] === 'invalid') return <button className="link" onClick={() => inspect({ tab: 'Verify' })}>Inspect integrity issues</button>
  switch (index) {
    case 0: return <><p>{display(events.find(e => e.kind === 'problem')?.detail || run.problem?.statement || run.title)}</p>
      {run.problem?.challenge_decl && <button className="link" onClick={() => jump(run.problem!.challenge_decl)}>Frozen statement</button>}</>
    case 1: return <><p>{display(events.find(e => e.kind === 'progress')?.summary ?? 'Prior-art search is incomplete.')}</p>
      {run.novelty && <Raw label="Search and comparison" value={run.novelty} />}</>
    case 2: return <>
      {run.falsify ? <p>{run.falsify.checked_points} test points · {run.falsify.counterexamples_found} counterexamples{run.falsify.self_test_refuted && ' · negative control refuted'}.</p> : <p>No falsification receipt.</p>}
      {run.score && <Raw label="Admission scorecard" value={run.score} />}
    </>
    case 3: return <Progress events={events} />
    case 4: return <>
      <p>{display(events.find(e => e.kind === 'receipt')?.summary ?? 'No passing receipt.')}</p>
      <code>{run.audit?.axioms?.join(' · ')}</code>
      <button className="link" onClick={() => inspect({ tab: 'Verify' })}>Verification receipt</button>
    </>
    case 5: return <>
      {run.claims.map(c => <button key={c.tex_label} className="link" onClick={() => inspect({ tab: 'Verify', claimId: c.tex_label, nodeId: c.lean_decl, file: undefined })}>
        {display(c.title)} · {display(c.tex_label)}
      </button>)}
      {run.files['06_paper/paper.pdf'] && <button className="link" onClick={() => read('paper.pdf')}>Open PDF</button>}
    </>
    default: return <>
      {run.formalist && <button className="link" onClick={() => read('FORMALIST_AUDIT.md')}>Formalist · {display(pretty(run.formalist.verdict))}</button>}
      {run.referee && <button className="link" onClick={() => read('REFEREE_AUDIT.md')}>Referee · {display(pretty(run.referee.verdict))}</button>}
      {run.files['07_referee/DEFENSE_RU.md'] && <button className="link" onClick={() => read('DEFENSE_RU.md')}>Defense RU</button>}
      <button className="link" onClick={() => inspect({ tab: 'Notes' })}>Scientific review</button>
    </>
  }
}

export function Worklog({ events, reveal }: { events: WorkEvent[]; reveal?: { stage: number } }) {
  const { run, lean } = useStudy()
  const log = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!reveal) return
    const row = log.current?.querySelector<HTMLDetailsElement>(`[data-stage="${reveal.stage + 1}"]`)
    if (row) { row.open = true; row.scrollIntoView({ block: 'start' }) }
  }, [reveal])
  const times = [undefined, run.novelty?.checked_at, run.falsify?.executed_at, undefined, run.audit?.timestamp_utc]
  const steps = lean.nodes.filter(theorem).length
  // Keep the latest evidence first; pending stages must not bury a blocker.
  const indices = stages.map((_, i) => i)
  const order = [...indices.filter(i => run.stages[i] !== 'missing').reverse(), ...indices.filter(i => run.stages[i] === 'missing')]
  return <div className="scroll events" ref={log}>
    {order.map(i => {
      const name = stages[i], state = run.stages[i]
      const Symbol = icons[i]
      const time = times[i]
      const records = events.filter(e => e.stage === i + 1)
      const hintCount = records.filter(e => e.kind === 'hint').length
      return <details className={`event ${state}`} data-stage={i + 1} key={name} open={i === 4 && state === 'complete'}>
        <summary><Symbol /><strong>{name}</strong><span className="takeaway">{display(summary(run, i, steps))}{hintCount > 0 && ` · ${hintCount} hint event${hintCount === 1 ? '' : 's'}`}</span>
          <time dateTime={time}>{time?.slice(11, 19)}</time>
          <span className="event-state"><i className={`dot ${state}`} />{stageLabel[state]} <code>{two(i + 1)}</code></span><ChevronDown />
        </summary>
        <div className="event-content"><Details index={i} events={records} />
          <Raw label="Artifact digests" value={Object.fromEntries(Object.entries(run.files).filter(([key]) => key.startsWith(two(i + 1))))} />
        </div>
      </details>
    })}
    {events.filter(e => e.kind === 'owner_action').map((e, i) => <div key={i} className="entry row">
      {display(pretty(e.summary))} · {e.ts_utc}<span className="grow" /><span className="event-state"><i className="dot complete" />Recorded</span>
    </div>)}
  </div>
}
