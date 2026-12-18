import { Fragment, useLayoutEffect, useRef, useState, type CSSProperties, type ReactNode } from 'react'
import { Check, Copy, Expand, MessageSquarePlus, Shrink, WrapText } from 'lucide-react'
import { consumers, currentSource, excerpt, nodeEvidence, sourcePath, type Declaration } from './model'
import { useStudy } from './study'
import { display } from './safety'
import { Icon, Pending, Select } from './ui'

const keywords = /^(?:def|theorem|lemma|private|protected|noncomputable|abbrev|structure|class|namespace|open|end|import|variable|where|by|have|let|fun|match|with|if|then|else|in|do|show|from|calc|instance|section)$/
const tactics = /^(?:exact|intro|rintro|apply|refine|rw|simp|simpa|only|linarith|nlinarith|ring|field_simp|omega|positivity|by_contra|by_cases|constructor|obtain|rcases|unfold|change|ext|norm_num|aesop|trivial|rfl|decide|cases|induction)$/
const types = /^(?:ℕ|ℝ|ℤ|ℚ|ℂ|Prop|Type|Sort|Set|Matrix|Fin|Bool|Nat|Real|Int|List|Option|Monotone|Convex|Continuous)$/u
const operators = /^(?:⁻¹|:=|[∀∃→↔∧∨¬≤≥≠∈∉⊆⊂∪∩∑∏ᵀ⊢⟨⟩+\-*/=<>^∣×])$/u

function identifier(text: string) {
  if (!text.includes('_')) return text
  return text.split(/(?<=_)/).map((part, i) => <Fragment key={i}>{i > 0 && <wbr />}{part}</Fragment>)
}
function tokenKind(text: string) {
  if (text === '/-' || text.startsWith('--')) return 'syn-comment'
  if (text === '"') return 'syn-string'
  if (text === 'sorry' || text === 'admit') return 'syn-hole'
  if (/^\d/.test(text)) return 'syn-num'
  if (keywords.test(text)) return 'syn-kw'
  if (tactics.test(text)) return 'syn-tactic'
  if (types.test(text)) return 'syn-type'
  return operators.test(text) ? 'syn-op' : ''
}

// Indentation is layout only. Tab stops are two columns, matching the CSS tab-size.
function continuation(line: string) {
  let columns = 0
  for (const char of line) {
    if (char === ' ') columns++
    else if (char === '\t') columns += 2 - columns % 2
    else break
  }
  return { '--indent': `${columns + 2}ch` } as CSSProperties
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
        parts.push(<span key={at} className={depth ? 'syn-comment' : 'syn-string'}>{line.slice(at, end)}</span>)
        if (text === '"') quoted = false
        if (text === '/-') depth++
        if (text === '-/') depth--
      } else if (match && text) {
        if (at < match.index) parts.push(line.slice(at, match.index))
        if (text === '/-') depth++
        if (text === '"') quoted = true
        const target = refs.get(text)
        const kind = tokenKind(text)
        if (target && !kind) parts.push(<button className="lean-ref" title={display(target)} key={at} onClick={() => jump(target)}>{identifier(text)}</button>)
        else parts.push(kind ? <span className={kind} key={at}>{text}</span> : identifier(text))
      } else parts.push(line.slice(at))
      at = end
    }
    return { parts, indent: continuation(line) }
  })
}

function Breadcrumb({ file, node }: { file: string; node?: Declaration }) {
  const { lean, jump, inspect } = useStudy()
  const options = lean.nodes.map(n => ({ value: n.id, label: display(`${n.file.split('/').at(-1)} › ${n.name}`),
    badge: display(n.kind), detail: display(`${n.file} · ${n.id} · Lines ${n.start}–${n.end}`) }))
  const indexed = new Set(lean.nodes.map(n => n.file))
  for (const path of Object.keys(lean.sources)) if (!indexed.has(path)) {
    options.push({ value: `file:${path}`, label: display(path), badge: 'File', detail: 'No indexed declarations' })
  }
  return <Select searchable label="Declaration" value={node?.id ?? `file:${file}`} options={options}
    title={display(node ? `${file} › ${node.id} · Lines ${node.start}–${node.end}` : file)}
    onChange={value => value.startsWith('file:') ? inspect({ file: value.slice(5), claimId: undefined, anchor: undefined }) : jump(value)} />
}
function Dependencies({ node }: { node: Declaration }) {
  const { run, lean, jump, inspect, claim } = useStudy()
  const target = run.problem?.target_decl
  const reached = consumers(lean.nodes, node.id)
  const linked = claim && reached.has(claim.lean_decl)
  const proves = linked && node.id === claim.lean_decl && nodeEvidence(run, lean, node) === 'Included in verified solution'
  return <div className="dependencies">
    {target && node.id !== target && reached.has(target) &&
      <button className="link" title={display(target)} onClick={() => jump(target)}>Used by main theorem →</button>}
    {linked && <button className="link linked-claim" onClick={() => inspect({ tab: 'Verify', claimId: claim.tex_label })}>
      {proves ? 'Proves' : node.id === claim.lean_decl ? 'Mapped claim' : 'Supports'}: {display(claim.title)} →
    </button>}
    {node.deps.length > 0 && <details><summary>Uses {node.deps.length} declaration{node.deps.length === 1 ? '' : 's'}</summary>
      {node.deps.map(id => <button key={id} className="link" onClick={() => jump(id)}>{display(id)}</button>)}
    </details>}
  </div>
}

function useSourceLayout() {
  const viewport = useRef<HTMLDivElement>(null)
  const [narrow, setNarrow] = useState(true)
  useLayoutEffect(() => {
    const el = viewport.current!
    const inspector = el.closest<HTMLElement>('.inspector')!
    const measure = () => {
      setNarrow(inspector.getBoundingClientRect().width < 520)
      el.parentElement!.classList.toggle('more-code', el.scrollWidth > el.clientWidth + el.scrollLeft + 1)
    }
    const observer = new ResizeObserver(measure)
    observer.observe(inspector)
    observer.observe(el.firstElementChild!)
    el.addEventListener('scroll', measure, { passive: true })
    measure()
    return () => { observer.disconnect(); el.removeEventListener('scroll', measure) }
  }, [])
  return { viewport, narrow }
}
type FocusProps = { focus: boolean; toggleFocus: () => void }
function Source({ node, file, focus, toggleFocus }: FocusProps & { node?: Declaration; file: string }) {
  const { run, lean, annotate, jump, view, inspect } = useStudy()
  const [fullFile, showFull] = useState('')
  const full = !node || fullFile === file
  const { viewport, narrow } = useSourceLayout()
  const wrap = view.wrap ?? (narrow && !focus)
  const first = useRef<HTMLDivElement>(null)
  const [copied, copiedText] = useState('')
  const revision = currentSource(run, lean, file)
  const source = lean.sources[file]
  const selection = node && !full
  const visible = selection ? excerpt(source, node) : source
  useLayoutEffect(() => {
    viewport.current?.scrollTo({ top: full ? first.current?.offsetTop ?? 0 : 0, left: 0, behavior: 'instant' })
  }, [node?.id, full, viewport])
  async function copy(text: string) {
    try { await navigator.clipboard.writeText(display(text)); copiedText('Copied') } catch { copiedText('Select text to copy') }
    window.setTimeout(() => copiedText(''), 1600)
  }
  return <div className="lean">
    <div className="source-tools row">
      <Breadcrumb node={node} file={file} />
      {node && <Select label="Source range" title={full ? 'Full file' : 'Excerpt'} value={full ? 'file' : 'excerpt'}
        onChange={value => value === 'location' ? copy(`${file}:${node.start}–${node.end}`) : showFull(value === 'file' ? file : '')}
        options={[{ value: 'excerpt', label: 'Excerpt' }, { value: 'file', label: 'Full file' }, { value: 'location', label: 'Copy location' }]} />}
      <Icon label="Wrap" aria-pressed={wrap} onClick={() => inspect({ wrap: !wrap })}><WrapText /></Icon>
      <Icon label="Copy" onClick={() => copy(visible)}>{copied === 'Copied' ? <Check /> : <Copy />}</Icon>
      <Icon label="Annotate declaration" disabled={!revision} onClick={() => revision && annotate(sourcePath(file) + (node ? `#${node.id}` : ''), revision)}>
        <MessageSquarePlus />
      </Icon>
      <Icon label={focus ? 'Exit focus' : 'Focus Lean'} aria-pressed={focus} onClick={toggleFocus}>{focus ? <Shrink /> : <Expand />}</Icon>
    </div>
    <div className="source" data-source={display(file)}>
      {copied && <span className="copy-result" role="status">{copied}</span>}
      <div className="source-scroll scroll" ref={viewport} tabIndex={0} role="region" aria-label="Lean source">
        <div className={wrap ? 'lines wrap' : 'lines'}>
          {syntax(visible, lean.nodes, node, jump).map(({ parts, indent }, i) => {
            const number = (selection ? node.start : 1) + i
            const selected = full && node && number >= node.start && number <= node.end
            return <div key={number} className={selected ? 'line selected' : 'line'}
              ref={number === node?.start ? first : null} data-line={number}>
              <i data-number={number} aria-hidden="true" />
              {/* An empty flex item collapses out of the browser's native text selection. */}
              <code style={indent}>{parts.length ? parts : <br />}</code>
            </div>
          })}
        </div>
      </div>
    </div>
    {!revision && <small className="warn">Source revision unavailable or changed. Annotation disabled.</small>}
    {node && <Dependencies key={node.id} node={node} />}
  </div>
}
export function Lean(props: FocusProps) {
  const { lean, node, view, leanError, retryLean } = useStudy()
  const files = Object.keys(lean.sources)
  const file = view.file && files.includes(view.file) ? view.file : node?.file ?? files[0]
  if (leanError) return <Pending error={leanError} retry={retryLean} />
  if (!file) return <div className="empty">No Lean source available.</div>
  return <Source file={file} node={node?.file === file ? node : undefined} {...props} />
}
