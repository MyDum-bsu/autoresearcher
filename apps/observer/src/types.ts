export interface Archive {
  opaque_id: string
  root_id: 'ar' | 'papers'
  title: string
  status: 'verified' | 'hash_checked' | 'hash_mismatch'
  sha256: string
  source_sha256: string
  proof_decl?: string
  referee?: string
  challenges: number
  has_explorer: boolean
}

export interface LeanNode {
  Name: string
  Kind: string
  File: string
  Line: number
  Source: string
  Deps: number[]
}

export interface ProofEvent {
  id: number
  db: string
  table: 'lemma_events' | 'candidate_events'
  created_at: string
  track: string
  run_id: string | null
  wave: number | null
  problem_id: string | null
  lemma_name: string | null
  stage: string | null
  sorry_before: number | null
  sorry_after: number | null
  sorry_velocity: number | null
  tactic_cascade_attempts: number | null
  tactic_cascade_hits: number | null
  tactic_cascade_hit_rate: number | null
  repl_latency_ms: number | null
  comparator_pass: boolean | null
  pass_at_k: number | null
  tokens_in: number | null
  tokens_out: number | null
  cost_usd: number | null
  notes: string | null
  candidate_id: string | null
  gate_id: number | null
  verdict: string | null
  outcome: string | null
  wall_ms: number | null
  lean_attempts: number | null
  challenge_sha256: string | null
  target: string | null
  reason: string | null
  evidence: string[] | null
  status: string
  archive_id?: string
}

export interface Snapshot {
  server_epoch: string
  databases: { name: string; db_gen: string; stale: boolean; schemas: string[] }[]
  stale: boolean
  archive_stale: boolean
  herdr_ok: boolean
  terminals: { address: string; root: string }[]
  metrics: {
    events: number
    active_runs: number
    kernel_verified_targets: number
    legacy_comparator_events: number
    compile_errors: number
    novelty_passes: number
    apollo_hit_rate: number | null
    median_repl_latency_ms: number | null
    owner_attested: string
  }
  events: ProofEvent[]
  archives: Archive[]
}

export type StreamState = 'Connecting' | 'Connected' | 'Reconnecting'
