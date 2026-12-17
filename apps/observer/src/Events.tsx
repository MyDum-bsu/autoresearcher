import { useState } from 'react'
import { Dialog, Icon, Led } from './controls'
import type { ProofEvent, Snapshot } from './types'

const numeric = (value: number | null) => value == null ? '—' : value.toLocaleString('en-US', { maximumFractionDigits: 2 })
const rate = (value: number | null) => value == null ? '—' : (value * 100).toFixed(1) + '%'
const duration = (value: number | null) => value == null ? '—' : numeric(value) + ' ms'

export function isUnread(data: Snapshot) {
  return data.stale && data.databases.every(db => db.schemas.length === 0)
}

export function Summary({ data }: { data: Snapshot }) {
  const m = data.metrics
  const active = m.active_runs
  const unread = isUnread(data)
  const cells = [
    ['Kernel-verified targets', numeric(unread ? null : m.kernel_verified_targets)],
    ['Legacy comparator events', numeric(unread ? null : m.legacy_comparator_events)],
    ['Apollo hit rate', rate(m.apollo_hit_rate)],
    ['Median REPL latency', duration(m.median_repl_latency_ms)],
    ['Owner Attested', m.owner_attested],
  ]
  return <section className="plate summary">
    <div className="flex items-center flex-wrap justify-between gap-2">
      <div className="flex items-center gap-4 flex-wrap">
        <h2>Proof telemetry</h2>
        <span className="run-state" title="Runs with events in the last two minutes">
          <Led tone={data.stale ? 'rust' : active ? 'green' : 'idle'} />
          {data.stale ? 'Stale DB' : active ? active + (active === 1 ? ' recent run' : ' recent runs') : 'Idle · No active runs'}
        </span>
      </div>
      <span className="quiet-text mono">{numeric(unread ? null : m.events)} {m.events === 1 && !unread ? 'event' : 'events'} · {data.databases.length} {data.databases.length === 1 ? 'database' : 'databases'}</span>
    </div>
    <dl className="counts">
      {cells.map(([title, value]) => <div key={title} className="well">
        <dt>{title}</dt><dd className="mono">{value}</dd>
      </div>)}
    </dl>
  </section>
}

const statusMap: Record<string, string> = {
  legacy_comparator: 'Legacy comparator',
  compile_error: 'Compile error',
  incomplete_evidence: 'Incomplete evidence',
  observed: 'Recorded',
  verified: 'Verified',
  dead_end: 'Dead end',
  search: 'Searching',
  PASS_NOVEL: 'Novelty passed',
}
const displayName = (e: ProofEvent) => e.target || e.lemma_name || e.candidate_id || e.problem_id || e.run_id || '—'
const statusName = (e: ProofEvent) => Object.hasOwn(statusMap, e.status) ? statusMap[e.status] : e.status.replaceAll('_', ' ')
const stageName = (e: ProofEvent) => e.stage || e.outcome || (e.verdict ? 'novelty' : '—')
const date = (e: ProofEvent) => e.created_at.slice(5, 19).replace('T', ' ')

function EventDetails({ event: e, select, close }: { event: ProofEvent; select: (id: string) => void; close: () => void }) {
  const fields = [
    ['Recorded', e.created_at], ['Database', e.db], ['Table', e.table], ['Track', e.track],
    ['Stage', stageName(e)], ['Status', statusName(e)], ['Run', e.run_id], ['Wave', numeric(e.wave)],
    ['Problem', e.problem_id], ['Candidate', e.candidate_id], ['Gate', numeric(e.gate_id)], ['Verdict', e.verdict],
    ['Comparator', e.comparator_pass == null ? '—' : e.comparator_pass ? 'Pass' : 'No pass'],
    ['Sorry count', numeric(e.sorry_before) + ' → ' + numeric(e.sorry_after)], ['Sorry velocity', numeric(e.sorry_velocity)],
    ['Tactic hits / attempts', numeric(e.tactic_cascade_hits) + ' / ' + numeric(e.tactic_cascade_attempts)],
    ['Cascade hit rate', rate(e.tactic_cascade_hit_rate)], ['Pass at k', rate(e.pass_at_k)],
    ['REPL latency', duration(e.repl_latency_ms)], ['Wall time', duration(e.wall_ms)],
    ['Lean attempts', numeric(e.lean_attempts)], ['Tokens in / out', numeric(e.tokens_in) + ' / ' + numeric(e.tokens_out)],
    ['Cost (USD)', e.cost_usd?.toString()], ['Challenge SHA-256', e.challenge_sha256],
  ]
  return <Dialog title={displayName(e)} onClose={close}>
    {e.archive_id && <button className="key primary" onClick={() => select(e.archive_id!)}>Show linked proof <Icon name="next" /></button>}
    {(e.reason || e.notes) && <p className="well notes">{e.reason || e.notes}</p>}
    {e.evidence?.length ? <p>Evidence · {e.evidence.join(', ')}</p> : null}
    <dl className="details">{fields.map(([term, value]) => <div key={term}><dt>{term}</dt><dd className="mono">{value || '—'}</dd></div>)}</dl>
  </Dialog>
}

export function Events({ data, select }: { data: Snapshot; select: (id: string) => void }) {
  const [selected, setSelected] = useState<ProofEvent>()
  const [filter, setFilter] = useState('')
  const [limit, setLimit] = useState(12)
  const unread = isUnread(data)
  const search = filter.trim().toLowerCase()
  const rows = data.events.filter(e => [displayName(e), e.track, stageName(e), statusName(e)].join(' ').toLowerCase().includes(search))
  return <section className="plate events">
    <div className="section-head flex items-center flex-wrap justify-between gap-2">
      <h2>Recent events</h2>
      {data.events.length > 0 && <label className="event-filter well flex items-center gap-2">
        <Icon name="search" />
        <input aria-label="Filter events" placeholder="Filter events" type="search" value={filter}
          onChange={event => { setFilter(event.target.value); setLimit(12) }} />
      </label>}
    </div>
    {rows.length === 0 ? <div className="empty">{unread ? 'Waiting for a readable telemetry database.' : filter ? 'No matching events.' : 'No telemetry yet. New events will appear here.'}</div> : <>
      <div className="event-row table-head" aria-hidden="true">
        <span>Time (UTC)</span><span>Track</span><span>Target or candidate</span><span>Stage</span><span>REPL latency</span><span>Result</span>
      </div>
      {rows.slice(0, limit).map(e => <button className="event-row quiet" key={[e.db, e.table, e.id].join('/')} onClick={() => setSelected(e)}>
        <time className="mono" dateTime={e.created_at}>{date(e)}</time><span className="mono">{e.track}</span>
        <strong className="mono" title={displayName(e)}>{displayName(e)}</strong>
        <span className="mono">{stageName(e)}</span><span className="mono">{duration(e.repl_latency_ms)}</span>
        <span className={'event-state ' + (e.status === 'compile_error' ? 'failure' : '')}>
          <Led tone={e.status === 'compile_error' ? 'rust' : e.status === 'verified' ? 'green' : 'idle'} />
          {statusName(e)}
        </span><Icon name="next" />
      </button>)}
      <footer className="flex flex-wrap items-center justify-between gap-2">
        <span className="quiet-text">Showing {Math.min(limit, rows.length)} of {rows.length} recent {rows.length === 1 ? 'event' : 'events'} · {data.metrics.novelty_passes} novelty {data.metrics.novelty_passes === 1 ? 'pass' : 'passes'} overall</span>
        {rows.length > limit && <button className="key" onClick={() => setLimit(limit + 25)}>Show more <Icon name="down" /></button>}
      </footer>
    </>}
    {selected && <EventDetails event={selected} select={id => { setSelected(undefined); select(id) }} close={() => setSelected(undefined)} />}
  </section>
}
