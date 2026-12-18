import { useLayoutEffect, useRef, useState } from 'react'
import { ArrowUpRight, Check, MessageSquarePlus } from 'lucide-react'
import { excerpt, paperPath, range, related, runPath, sourcePath, type Claim, type Declaration, type Run } from './model'
import { useArtifact } from './live'
import { useStudy } from './study'
import { display } from './safety'
import { Icon, Pending, Raw } from './ui'
import { Statement } from './Reader'

const keywords = /^(?:private|protected|def|abbrev|theorem|structure|class|namespace|end|import|open|noncomputable|variable|lemma|where|if|then|else|instance)$/
const tactics = /^(?:by|have|exact|linarith|nlinarith|intro|constructor|rw|obtain|show|by_contra|apply|refine|rintro|simp|only|simpa|calc|field_simp|ring|by_cases|let|fun|rcases|change|rfl|cases|induction|unfold)$/
function syntax(line: string, refs: Set<string>) {
  return display(line).split(/(--.*|"(?:[^"\\]|\\.)*"|[\p{L}\p{N}_']+(?:\.[\p{L}\p{N}_']+)*)/gu).map((s, i) => {
    const kind = keywords.test(s) ? 'keyword' : tactics.test(s) ? 'tactic' : refs.has(s) ? 'ok'
      : s.startsWith('--') ? 'comment' : /^\d|^"/.test(s) ? 'number' : ''
    return kind ? <span className={kind} key={i}>{s}</span> : s
  })
}
function Source({ node, file }: { node?: Declaration; file: string }) {
  const { run, lean, annotate, jump, claim, inspect } = useStudy()
  const [full, showFull] = useState(false)
  const viewport = useRef<HTMLDivElement>(null)
  const first = useRef<HTMLDivElement>(null)
  const [copied, copiedText] = useState('')
  const filePath = sourcePath(file)
  const source = lean.sources[file]
  const selection = node && !full
  const visible = selection ? excerpt(source, node) : source
  const refs = new Set(lean.nodes.flatMap(n => [n.name, n.id]))
  const linked = node && claim && related(lean.nodes, [claim], node.id).length > 0
  useLayoutEffect(() => {
    if (viewport.current && first.current) viewport.current.scrollTop = first.current.offsetTop
  }, [node?.id, full])
  return <>
    <div className="source-heading">
      <div className="row"><strong>{display(node?.name ?? file)}</strong><span className="grow" />
        <Icon label="Annotate declaration" disabled={!run.files[filePath]}
          onClick={() => annotate(filePath + (node ? `#${node.id}` : ''), run.files[filePath])}><MessageSquarePlus /></Icon>
      </div>
      <div className="row"><span>{node?.kind ?? 'Source'}{node && ` · ${range(node)}`}</span><span className="grow" />
        {node && <button onClick={() => showFull(!full)}>{full ? 'Selection' : 'Full file'}</button>}
        <button onClick={async () => {
          try { await navigator.clipboard.writeText(visible); copiedText('Copied') } catch { copiedText('Select text') }
          window.setTimeout(() => copiedText(''), 1600)
        }}>{copied || 'Copy'}</button>
      </div>
    </div>
    <div className="source scroll" data-source={display(file)} ref={viewport}>
      {visible.split('\n').map((line, i) => {
        const number = (selection ? node.start : 1) + i
        return <div key={number} className={`line ${node && number >= node.start && number <= node.end ? 'selected' : ''}`}
          ref={number === node?.start ? first : null} data-line={number}>
          <i aria-hidden="true">{number}</i><code>{syntax(line, refs)}{'\n'}</code>
        </div>
      })}
    </div>
    {linked && <button className="linked-claim" onClick={() => inspect({ tab: 'Verify', claimId: claim.tex_label })}>
      <span className="row">Linked claim<span className="grow" /><code>{display(claim.tex_label)}</code><ArrowUpRight /></span>
      <strong>{display(claim.title)}</strong>
    </button>}
    {node && <div className="pad dependencies">
      {run.problem && node.id !== run.problem.target_decl && lean.nodes.some(n => n.id === run.problem!.target_decl) &&
        <button className="link" onClick={() => jump(run.problem!.target_decl)}>Proof target · {display(run.problem.target_decl)}</button>}
      <details><summary>Direct dependencies · {node.deps.length}</summary>
        {node.deps.map(id => <button key={id} className="link" onClick={() => jump(id)}>{display(id)}</button>)}
      </details>
    </div>}
  </>
}
export function Lean() {
  const { lean, node, jump, view, inspect, leanError, retryLean } = useStudy()
  const files = Object.keys(lean.sources)
  const file = view.file && files.includes(view.file) ? view.file : node?.file ?? files[0]
  if (leanError) return <Pending error={leanError} retry={retryLean} />
  if (!file) return <div className="empty">No Lean source available.</div>
  const declarations = lean.nodes.filter(n => n.file === file)
  const active = node?.file === file ? node : undefined
  return <div className="lean scroll" key={active?.id ?? file}>
    <div className="source-picker">
      <select value={file} aria-label="Lean file" onChange={e => {
        const file = e.target.value
        inspect({ file, nodeId: lean.nodes.find(n => n.file === file)?.id, claimId: undefined })
      }}>{files.map((name, i) => <option key={i} value={name}>{display(name)}</option>)}</select>
      {active && <select value={active.id} aria-label="Declaration" onChange={e => jump(e.target.value)}>
        {declarations.map(n => <option key={n.id} value={n.id}>{n.start} · {display(n.name)}</option>)}
      </select>}
    </div>
    <Source file={file} node={active} />
  </div>
}

function metricRows(cells: { row_key: string; expected: string }[]) {
  const rows = new Map<string, string[]>()
  for (const cell of cells) {
    if (!rows.has(cell.row_key)) rows.set(cell.row_key, [])
    rows.get(cell.row_key)!.push(display(String(cell.expected)))
  }
  return Array.from(rows.values())
}
function TableMetrics({ data }: { data: NonNullable<Run['tables']> }) {
  // The scanner accepts an arbitrary JSON object here, including partial builds.
  const valid = Array.isArray(data.tables) && data.tables.every(t => Array.isArray(t?.cells)
    && t.cells.every(c => typeof c?.row_key === 'string' && c.expected != null))
  if (!valid) return <Raw label="Table metrics" value={data} />
  return <details><summary>Table metrics · {data.tables.reduce((sum, t) => sum + t.cells.length, 0)} cells</summary>
    {data.tables.map((t, i) => <details key={i}><summary>{display(String(t.label))} · {t.cells.length}</summary>
      <div className="scroll"><table><tbody>{metricRows(t.cells).map((row, j) => <tr key={j}>
        {row.map((cell, k) => <td key={k}>{cell}</td>)}
      </tr>)}</tbody></table></div>
    </details>)}
    {Array.isArray(data.scalars) && data.scalars.filter(Boolean).map((s, i) => <div className="row" key={i}><code>{display(String(s.name))}</code><span className="grow" />{display(String(s.value))}</div>)}
  </details>
}
function ClaimMap({ claim }: { claim: Claim }) {
  const { run, node, lean, read, inspect, annotate, jump } = useStudy()
  const path = paperPath('paper.tex')
  const tex = useArtifact(`${runPath(run.id)}/documents/paper.tex`, run.files[path])
  const target = lean.nodes.find(n => n.id === claim.lean_decl)
  const supports = node && related(lean.nodes, [claim], node.id).length > 0
  return <div className="claim-map">
    <div className="row"><h3>Claim map</h3><span className="grow" />
      <Icon label="Annotate claim" onClick={() => annotate(`${path}#${claim.tex_label}`, run.files[path])}><MessageSquarePlus /></Icon>
    </div>
    <div className="claim-tabs">{run.claims.map((c, i) => <button key={c.tex_label} aria-pressed={claim === c} title={display(c.title)}
      onClick={() => inspect({ claimId: c.tex_label, nodeId: c.lean_decl, file: undefined })}>Claim {i + 1}</button>)}</div>
    <h3>{display(claim.title)}</h3>
    <div className="row"><code>{display(claim.tex_label)}</code><span className="grow" />
      <button className="link" onClick={() => read('paper.tex', claim)}>paper.tex · {range(claim)}</button></div>
    {typeof tex.data === 'string' ? <Statement text={excerpt(tex.data, claim)} /> : <Pending {...tex} />}
    {node && node !== target && <p>{display(node.name)} {supports ? 'is upstream of this proof.' : 'has no indexed path to this proof.'}</p>}
    <strong>Mapped proof</strong>
    <button className="link" onClick={() => jump(claim.lean_decl)}>{display(claim.lean_decl)} {target && range(target)}</button>
    {run.problem?.challenge_decl && <button className="link" onClick={() => jump(run.problem!.challenge_decl)}>View frozen statement</button>}
    <Raw label="claim_map.json · binding" value={claim} />
  </div>
}
export function Verify() {
  const { run, claim } = useStudy()
  const a = run.audit
  return <div className="verification scroll pad">
    <div className="row"><h3>{run.historical_complete ? 'Kernel verified' : 'Not verified'}</h3><span className="grow" />
      <span className={run.integrity_ok ? 'ok' : 'error'}>{run.integrity_ok ? 'Integrity OK' : 'Integrity conflict'}</span>
    </div>
    {!run.integrity_ok && <pre>{display(run.integrity_issues.join('\n'))}</pre>}
    {a ? <>
      <div className="checks">
        <span>{a.leanchecker_pass ? <Check /> : 'Failed · '}Leanchecker</span>
        <span>{a.comparator_pass ? <Check /> : 'Failed · '}Comparator</span><span>{a.sorry_count ?? '—'} sorry</span>
      </div>
      <p>Axioms</p><code>{display(a.axioms?.join(' · ') ?? '—')}</code>
      <Raw label="audit-receipt.json" value={a} />
    </> : <p>No kernel receipt available.</p>}
    {run.tables && <TableMetrics data={run.tables} />}
    {claim ? <ClaimMap claim={claim} /> : <p>No bound paper claims.</p>}
  </div>
}
