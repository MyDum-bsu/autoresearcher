import { Fragment, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { ArrowUpRight, Check, MessageSquarePlus } from 'lucide-react'
import { excerpt, paperPath, range, related, runPath, sourcePath, type Claim, type Declaration, type Run } from './model'
import { useArtifact } from './live'
import { useStudy } from './study'
import { display } from './safety'
import { Icon, Pending, Raw, Select } from './ui'
import { Statement } from './Reader'

const keywords = /^(?:def|theorem|lemma|private|protected|noncomputable|abbrev|structure|class|namespace|open|end|import|variable|where|by|have|let|fun|match|with|if|then|else|in|do|show|from|calc|instance|section)$/
const tactics = /^(?:exact|intro|rintro|apply|refine|rw|simp|simpa|only|linarith|nlinarith|ring|field_simp|omega|positivity|by_contra|by_cases|constructor|obtain|rcases|unfold|change|ext|norm_num|aesop|trivial|rfl|decide|cases|induction)$/
const types = /^(?:ℕ|ℝ|ℤ|ℚ|ℂ|Prop|Type|Sort|Set|Matrix|Fin|Bool|Nat|Real|Int|List|Option|Monotone|Convex|Continuous)$/u
const operators = /^(?:⁻¹|:=|[∀∃→↔∧∨¬≤≥≠∈∉⊆⊂∪∩∑∏ᵀ⊢⟨⟩])$/u

function identifier(text: string) {
  if (!text.includes('_')) return text
  return text.split(/(?<=_)/).map((part, i) => <Fragment key={i}>{i > 0 && <wbr />}{part}</Fragment>)
}

function tokenKind(text: string) {
  if (text === '/-' || text.startsWith('--')) return 'comment'
  if (text === '"' || /^\d/.test(text)) return 'syn-num'
  if (keywords.test(text)) return 'syn-kw'
  if (tactics.test(text)) return 'syn-tactic'
  if (types.test(text)) return 'syn-type'
  return operators.test(text) ? 'syn-op' : ''
}

function syntax(source: string, nodes: Declaration[], active: Declaration | undefined, jump: (id: string) => void) {
  // Only link unambiguous short names. A qualified reference can still point
  // from a Solution theorem to the identically named Challenge definition.
  const refs = new Map<string, string | undefined>()
  for (const n of nodes) refs.set(n.name, refs.has(n.name) ? undefined : n.id)
  for (const n of nodes) refs.set(n.id, n.id)
  if (active) { refs.delete(active.name); refs.delete(active.id) }

  // Keep Lean's nested block comments and strings opaque across physical lines.
  // ᵀ is a Unicode letter but acts as a postfix operator, even in Aᵀ.
  const tokens = /--.*|\/-|"|:=|⁻¹|ᵀ|\d+(?:\.\d+)?|(?:(?!ᵀ)[\p{L}\p{M}\p{N}_']|\.(?=[\p{L}_]))+|\S/gu
  const block = /\/-|-\//g
  const string = /\\.|"/g
  let depth = 0, quoted = false
  return display(source).split('\n').map(line => {
    const parts: ReactNode[] = []
    let at = 0
    while (at < line.length) {
      const scan = depth ? block : quoted ? string : tokens
      scan.lastIndex = at
      const match = scan.exec(line)
      const text = match?.[0]
      const end = match ? scan.lastIndex : line.length
      if (depth || quoted) {
        parts.push(<span key={at} className={depth ? 'comment' : 'syn-num'}>{line.slice(at, end)}</span>)
        if (text === '"') quoted = false
        if (text === '/-') depth++
        if (text === '-/') depth--
      } else if (match && text) {
        if (at < match.index) parts.push(line.slice(at, match.index))
        if (text === '/-') depth++
        if (text === '"') quoted = true
        const target = refs.get(text)
        const kind = tokenKind(text)
        if (target) parts.push(<button className="lean-ref" title={display(target)} key={at} onClick={() => jump(target)}>{identifier(text)}</button>)
        else parts.push(kind ? <span className={kind} key={at}>{text}</span> : identifier(text))
      } else parts.push(line.slice(at))
      at = end
    }
    return parts
  })
}
type SourceProps = { node?: Declaration; file: string; wrap: boolean; toggleWrap: () => void }
function Source({ node, file, wrap, toggleWrap }: SourceProps) {
  const { run, lean, annotate, jump, claim, inspect } = useStudy()
  const [full, showFull] = useState(false)
  const viewport = useRef<HTMLDivElement>(null)
  const first = useRef<HTMLDivElement>(null)
  const [copied, copiedText] = useState('')
  const filePath = sourcePath(file)
  const source = lean.sources[file]
  const selection = node && !full
  const visible = selection ? excerpt(source, node) : source
  const title = display(node?.name ?? file)
  const linked = node && claim && related(lean.nodes, [claim], node.id).length > 0
  useLayoutEffect(() => {
    viewport.current?.scrollTo({ top: full ? first.current?.offsetTop ?? 0 : 0, left: 0, behavior: 'instant' })
  }, [node?.id, full, wrap])
  return <>
    <div className="source-heading">
      <div className="row">
        {node && <span className="declaration-kind">{node.kind}</span>}
        <strong title={title}>{identifier(title)}</strong>
        <Icon label="Annotate declaration" disabled={!run.files[filePath]}
          onClick={() => annotate(filePath + (node ? `#${node.id}` : ''), run.files[filePath])}><MessageSquarePlus /></Icon>
      </div>
      <div className="row"><span>{node ? range(node) : 'Source'}</span><span className="grow" />
        {node && <button onClick={() => showFull(!full)}>{full ? 'Selection' : 'Full file'}</button>}
        <button aria-pressed={wrap} onClick={toggleWrap}>Wrap</button>
        <button onClick={async () => {
          try { await navigator.clipboard.writeText(visible); copiedText('Copied') } catch { copiedText('Select text') }
          window.setTimeout(() => copiedText(''), 1600)
        }}>{copied || 'Copy'}</button>
      </div>
    </div>
    <div className="source" data-source={display(file)}>
      <div className="source-scroll scroll" ref={viewport} tabIndex={0} role="region" aria-label="Lean source">
        <div className={wrap ? 'lines wrap' : 'lines'}>
          {syntax(visible, lean.nodes, node, jump).map((line, i) => {
            const number = (selection ? node.start : 1) + i
            const selected = full && node && number >= node.start && number <= node.end
            return <div key={number} className={selected ? 'line selected' : 'line'}
              ref={number === node?.start ? first : null} data-line={number}>
              <i aria-hidden="true">{number}</i><code>{line}{'\n'}</code>
            </div>
          })}
        </div>
      </div>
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
  const [wrap, setWrap] = useState(false)
  const files = Object.keys(lean.sources)
  const file = view.file && files.includes(view.file) ? view.file : node?.file ?? files[0]
  if (leanError) return <Pending error={leanError} retry={retryLean} />
  if (!file) return <div className="empty">No Lean source available.</div>
  const declarations = lean.nodes.filter(n => n.file === file)
  const active = node?.file === file ? node : undefined
  return <div className="lean scroll" key={active?.id ?? file}>
    <div className="source-picker">
      <Select value={file} label="Lean file" options={files.map(value => ({ value, label: display(value) }))}
        onChange={file => inspect({ file, nodeId: lean.nodes.find(n => n.file === file)?.id, claimId: undefined })} />
      {active && <Select value={active.id} label="Declaration" onChange={jump}
        options={declarations.map(n => ({ value: n.id, label: `${n.start} · ${display(n.name)}` }))} />}
    </div>
    <Source file={file} node={active} wrap={wrap} toggleWrap={() => setWrap(!wrap)} />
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
    {typeof tex.data === 'string' ? <Statement text={excerpt(tex.data, claim)} paper={tex.data} /> : <Pending {...tex} />}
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
