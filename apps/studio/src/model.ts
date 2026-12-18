export type Role = 'owner' | 'advisor'
export type User = { id: number; login: string; role: Role; disabled: boolean }
export type Session = { user: User; csrf_token: string }
export type Budget = { max_waves: number; max_wall_minutes: number }
export type Capabilities = { mode: string; stages: string[]; hint_writes: boolean }
export type Stage = 'missing' | 'partial' | 'complete' | 'invalid' | 'barrier'
export type RunList = { runs: Summary[]; capabilities: Capabilities }
export interface Summary {
  id: string; title: string; track: string; stages: Stage[]; running: boolean; parent_run_id?: string
  waves_display: number; wall_minutes: number; sorry_count: number; budget_cap: Budget; effective_budget: Budget
  historical_complete: boolean; integrity_ok: boolean; integrity_issues: string[]; eligible_for_new_compute: boolean
}
export type Span = { start: number; end: number }
export type Declaration = Span & { id: string; name: string; kind: string; file: string; deps: string[] }
export type Claim = Span & { paper_claim_id: string; title: string; tex_label: string; lean_decl: string; audit_receipt_sha256: string }
export type LeanIndex = { sources: Record<string, string>; nodes: Declaration[]; claims: Claim[] }
export interface Run extends Summary {
  files: Record<string, string>; fingerprints: Record<number, string>; claims: Claim[]
  problem: { challenge_decl: string; target_decl: string; statement: string } | null
  novelty: { verdict: string; checked_at: string; search: string; comparison: string } | null
  score: { verdict: string; sum: number } | null
  falsify: { checked_points: number; counterexamples_found: number; self_test_refuted: boolean; executed_at: string } | null
  meta: { status: string } | null
  audit: {
    status: string; comparator_pass: boolean; leanchecker_pass: boolean; axioms: string[]; elapsed_ms: number
    sorry_count: number; lean_version: string; timestamp_utc: string
  } | null
  tables: {
    tables: { label: string; cells: { row_key: string; col: number; expected: string }[] }[]
    scalars: { name: string; value: string }[]
  } | null
  formalist: { verdict: string } | null
  referee: { verdict: string } | null
}
export type WorkEvent = {
  kind: string; stage?: number; summary: string; detail?: string; ts_utc?: string; hint_id?: string; wave?: number; declaration?: string
}
export type Hint = {
  hint_id: string; actor_login?: string; body?: string; status: 'queued' | 'delivered' | 'acknowledged'; wave: number; ts_utc: string
}
type Entry = { id: number; actor_id: number; created_at: number; body: string }
export type Anchor = { anchor: string; revision_sha256: string }
export type Annotation = Entry & Anchor
export type Proposal = Entry & { title: string; promoted: boolean }
export type Verdict = Entry & { stage: number; decision: string; fingerprint: string; superseded: boolean }
export type Audit = { id: number; event: string; created_at: number; actor_id?: number; target_id?: number; run_id?: string; hint_id?: string }

export const modes = ['Split', 'Graph', 'Worklog'] as const
export type Mode = typeof modes[number]
export const tabs = ['Lean', 'Verify', 'Paper', 'Notes'] as const
export type Tab = typeof tabs[number]
export const stages = ['Intake', 'Novelty', 'Falsify', 'Proof', 'Verify', 'Paper', 'Referee']
export const two = (n: number) => String(n).padStart(2, '0')
export const stageNumber = (run: Summary) => run.stages.findLastIndex(s => s !== 'missing') + 1
export const range = (span: Span) => `L${span.start}–${span.end}`
export const excerpt = (source: string, span: Span) => source.split('\n').slice(span.start - 1, span.end).join('\n')
export const pretty = (s = '') => s.slice(0, 1).toUpperCase() + s.slice(1).toLowerCase().replaceAll('_', ' ').replace('arxiv', 'arXiv')
export const date = (seconds: number) => new Date(seconds * 1000).toISOString().slice(0, 16).replace('T', ' ') + ' UTC'
export const runPath = (id: string) => `/runs/${encodeURIComponent(id)}`
export const sourcePath = (file: string) => (file === 'Challenge.lean' ? '01_intake/' : '04_proof/') + file
export const theorem = (node: Declaration) => ['lemma', 'theorem'].includes(node.kind)
export const papers = {
  'DEFENSE_RU.md': '07_referee', 'paper.pdf': '06_paper', 'paper.tex': '06_paper',
  'FORMALIST_AUDIT.md': '07_referee', 'REFEREE_AUDIT.md': '07_referee', 'BARRIER_REPORT.md': '04_proof',
}
export type Paper = keyof typeof papers
export const paperPath = (name: Paper) => `${papers[name]}/${name}`
export const documents = (run: Run) => (Object.keys(papers) as Paper[]).filter(name => run.files[paperPath(name)])

export function code(run: Pick<Summary, 'id'>) {
  const slug = run.id.replace(/^\d{4}-\d\d-/, '')
  const series = slug.match(/^([a-z]+)-t(\d+)(?:-|$)/i)
  const suffix = slug.match(/(?:-r\d+)+$/)?.[0] ?? ''
  if (series) return `${series[1].toUpperCase()} T-${series[2]}${suffix}`
  return slug.replace(/^(moonshot|wave\w+)-/, '').split('-').map(s => s.length === 2 ? s.toUpperCase() : pretty(s)).join(' ')
}

export function status(run: Summary) {
  if (!run.integrity_ok) return 'Conflict'
  if (run.stages.includes('barrier')) return 'Barrier'
  if (run.running) return 'Running'
  if (run.stages.includes('partial')) return 'Partial'
  if (run.historical_complete) return 'Verified'
  return run.stages[2] === 'complete' ? 'Admitted' : 'Pending'
}

export const stageLabel: Record<Stage, string> = {
  complete: 'Passed', partial: 'In progress', missing: 'Pending', invalid: 'Invalid', barrier: 'Barrier',
}
export function progress(run: Summary) {
  const at = (state: Stage) => stages[run.stages.indexOf(state)]
  const count = `${run.stages.filter(s => s === 'complete').length}/${stages.length}`
  if (!run.integrity_ok) return at('invalid') ? `Invalid at ${at('invalid')} · Check evidence` : 'Integrity conflict'
  if (at('barrier')) return `Blocked at ${at('barrier')} · Barrier`
  if (run.running) return `Running · ${count} passed`
  if (at('partial')) return `${at('partial')} partial · ${count} passed`
  if (run.historical_complete) return `Verified · ${count}`
  if (run.stages[2] === 'complete' && run.stages[3] === 'missing') return 'Awaiting Proof · Admitted'
  return at('missing') ? `Awaiting ${at('missing')} · ${count} passed` : `${count} passed`
}

// An upstream lemma supports a mapped declaration; it isn't itself a paper claim.
export function related(nodes: Declaration[], claims: Claim[], id: string) {
  const reached = new Set([id])
  for (const node of nodes) if (node.deps.some(dep => reached.has(dep))) reached.add(node.id)
  // Prefer a topical title only among actual mapped proofs. This affects
  // reading order, never the binding or reachability of a paper claim.
  const terms = id.split('.').at(-1)!.split(/_|(?=[A-Z])/).filter(w => w.length > 3)
  const relevant = (c: Claim) => terms.some(w => c.title.toLowerCase().includes(w.toLowerCase()))
  return claims.filter(c => reached.has(c.lean_decl)).sort((a, b) => Number(relevant(b)) - Number(relevant(a)))
}

export function isStale(run: Run, note: Anchor) {
  const [path] = note.anchor.split('#')
  if (/^0[1-7]_/.test(path)) return run.files[path] !== note.revision_sha256 || run.integrity_issues.includes(path)
  return ![...Object.values(run.files), ...Object.values(run.fingerprints)].includes(note.revision_sha256)
}
