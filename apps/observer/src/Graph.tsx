import { useEffect, useMemo, useRef, useState } from 'react'
import { useGraph } from './api'
import { ExplorerButton, Icon } from './controls'
import type { Archive, LeanNode } from './types'

const label = (node: LeanNode) => node.Name.split('.').at(-1)!
const shortFile = (file: string) => file.split('/').slice(-2).join('/')
const compact = (s: string, limit: number) => s.length > limit ? s.slice(0, limit - 1) + '…' : s

const vertical = matchMedia('(max-width: 580px)')
type Point = { x: number; y: number }

function layout(nodes: LeanNode[], active: number, narrow: boolean) {
  const levels: number[] = []
  const parents = nodes.flatMap((n, i) => n.Deps.includes(active) ? [i] : [])
  const upstream = new Set<number>()
  const walk = (i: number) => {
    if (upstream.has(i)) return
    upstream.add(i)
    nodes[i].Deps.forEach(walk)
  }
  walk(active)
  let columns: number[][] = []
  if (nodes.length <= 16) {
    const depth = (i: number): number => levels[i] ??= 1 + Math.max(-1, ...nodes[i].Deps.map(depth))
    nodes.forEach((_, i) => (columns[depth(i)] ??= []).push(i))
  }
  // A local neighborhood keeps large papers legible. The list and inspector
  // still expose every declaration and all of its direct references.
  const local = !columns.length || columns.length > 5 || columns.some(col => col.length > 5)
  if (local) columns = [nodes[active].Deps.slice(0, 5), [active], parents.slice(0, 5)].filter(col => col.length)
  const points = new Map<number, Point>()
  const nodeWidth = narrow ? 232 : columns.length <= 3 ? 226 : 168
  if (narrow) {
    const order = columns.flat()
    order.forEach((idx, i) => points.set(idx, { x: 177, y: i * 62 + 32 }))
    return { width: 300, height: order.length * 62 + 2, nodeWidth, points, upstream, local }
  }
  const stride = nodeWidth + 40
  const width = Math.max(540, columns.length * stride - 18)
  const height = Math.max(238, ...columns.map(col => col.length * 68 + 10))
  columns.forEach((col, c) => col.forEach((idx, r) => {
    const x = (width - stride * (columns.length - 1)) / 2 + c * stride
    const y = height / 2 + (r - (col.length - 1) / 2) * Math.min(92, (height - 10) / col.length)
    points.set(idx, { x, y })
  }))
  return { width, height, nodeWidth, points, upstream, local }
}

// Route a long reference through the nearest clear lane between columns.
// Adjacent nodes only need a single curve between their two ports.
function linkPath(src: Point, dst: Point, points: Map<number, Point>, height: number, nodeWidth: number, narrow: boolean) {
  if (narrow) {
    const lane = Math.max(5, 45 - Math.abs(src.y - dst.y) / 12)
    const dir = Math.sign(dst.y - src.y)
    return ['M', 61, src.y, 'H', lane + 8, 'Q', lane, src.y, lane, src.y + dir * 8,
      'V', dst.y - dir * 8, 'Q', lane, dst.y, lane + 8, dst.y, 'H', 58].join(' ')
  }
  const start = src.x + nodeWidth / 2, end = dst.x - nodeWidth / 2 - 3
  const between = [...points.values()].filter(p => src.x < p.x && p.x < dst.x)
  if (!between.length) {
    const mid = (start + end) / 2
    return ['M', start, src.y, 'C', mid, src.y, mid, dst.y, end, dst.y].join(' ')
  }
  const options = Array.from({ length: Math.floor(height - 8) }, (_, i) => i + 4)
    .filter(y => between.every(p => Math.abs(p.y - y) >= 33))
  const distance = (y: number) => Math.abs(src.y - y) + Math.abs(dst.y - y)
  const lane = options.sort((a, b) => distance(a) - distance(b))[0] ?? 4
  return ['M', start, src.y, 'C', start + 24, src.y, start + 12, lane, start + 38, lane,
    'H', end - 37, 'C', end - 8, lane, end - 22, dst.y, end, dst.y].join(' ')
}

function Diagram({ nodes, active, choose }: { nodes: LeanNode[]; active: number; choose: (i: number) => void }) {
  const [narrow, setNarrow] = useState(vertical.matches)
  useEffect(() => {
    const update = () => setNarrow(vertical.matches)
    vertical.addEventListener('change', update)
    return () => vertical.removeEventListener('change', update)
  }, [])
  const { width, height, nodeWidth, points, upstream, local } = useMemo(() => layout(nodes, active, narrow), [nodes, active, narrow])
  const ids = [...points.keys()]
  const svg = useRef<SVGSVGElement>(null)
  const edges = ids.flatMap(i => nodes[i].Deps.filter(j => points.has(j) && (!local || i === active || j === active)).map(j => {
    const src = points.get(j)!
    const dst = points.get(i)!
    const d = linkPath(src, dst, points, height, nodeWidth, narrow)
    const lit = upstream.has(i) && upstream.has(j)
    return <path key={i + '-' + j} d={d} className={lit ? 'linked' : ''}
      markerEnd={lit ? 'url(#arrow-ink)' : 'url(#arrow-muted)'} />
  }))
  return <div className="diagram-stage">
    <svg ref={svg} className="diagram" viewBox={['0 0', width, height].join(' ')}
      role="group" aria-label={local ? 'Selected declaration and neighboring references' : 'Source references'}>
      <defs>
        {['ink', 'muted'].map(kind => <marker key={kind} id={'arrow-' + kind} markerWidth="6" markerHeight="6"
          refX="5" refY="3" orient="auto"><path d="M0 0L6 3L0 6z" /></marker>)}
      </defs>
      <g className="edges">{edges}</g>
      {ids.map((idx, pos) => {
        const node = nodes[idx], point = points.get(idx)!
        const text = compact(label(node), nodeWidth > 200 ? 28 : 22)
        const move = (delta: number) => {
          const next = ids[(pos + delta + ids.length) % ids.length]
          svg.current?.querySelector<SVGGElement>('[data-index="' + next + '"]')?.focus()
        }
        return <g key={idx} data-index={idx} className={'node ' + (upstream.has(idx) ? 'upstream' : '')}
          role="button" aria-pressed={idx === active} tabIndex={idx === active ? 0 : -1}
          transform={'translate(' + (point.x - nodeWidth / 2) + ' ' + (point.y - 25) + ')'}
          aria-label={node.Kind + ' ' + node.Name} onClick={() => choose(idx)} onKeyDown={event => {
            if (['ArrowRight', 'ArrowDown', 'ArrowLeft', 'ArrowUp'].includes(event.key)) {
              event.preventDefault()
              move(['ArrowRight', 'ArrowDown'].includes(event.key) ? 1 : -1)
            } else if (event.key === 'Enter' || event.key === ' ') {
              event.preventDefault()
              choose(idx)
            }
          }}>
          <title>{node.Name + ' · ' + shortFile(node.File) + ' L' + node.Line}</title>
          <rect className="node-shadow" width={nodeWidth} height="50" y="2" rx="7" />
          <rect className="node-face" width={nodeWidth} height="50" rx="7" />
          <text className="kind" x="11" y="17">{node.Kind}</text>
          <text className="file" x={nodeWidth - 11} y="17" textAnchor="end">{compact(node.File.split('/').at(-1)!, 14)}</text>
          <text className="node-name" x="11" y="37" lengthAdjust="spacingAndGlyphs"
            textLength={text.length * 7.8 > nodeWidth - 22 ? nodeWidth - 22 : undefined}>{text}</text>
        </g>
      })}
    </svg>
    {local && <small className="local-caption">Nearest references · {ids.length} of {nodes.length} declarations</small>}
  </div>
}

function Inspector({ nodes, active, choose }: { nodes: LeanNode[]; active: number; choose: (i: number) => void }) {
  const node = nodes[active]
  const lines = node.Source.split('\n')
  const keywords = /(\b(?:def|theorem|lemma|abbrev|have|by|exact|intro|apply|unfold|rw|simp|let|where|instance)\b)/g
  return <article className="inspector" aria-label="Lean source inspector">
    <div className="source-heading flex flex-wrap items-baseline justify-between gap-2">
      <h3 className="mono" aria-live="polite"><span>{node.Kind}</span> {label(node)}</h3>
      <span className="mono" title={node.File}>{shortFile(node.File)} · L{node.Line}{lines.length > 1 && '–' + (node.Line + lines.length - 1)}</span>
    </div>
    <pre tabIndex={0} key={active} className="well source" aria-label="Lean source"><code>
      {lines.map((line, i) => <span className="source-line" key={i}>
        <span className="line-number" aria-hidden="true">{node.Line + i}</span>
        <span>{line.split(keywords).map((part, j) => j % 2 ? <b key={j}>{part}</b> : part)}{'\n'}</span>
      </span>)}
    </code></pre>
    <div className="refs flex items-center flex-wrap gap-1">
      <span>References</span>
      {node.Deps.length ? node.Deps.map(idx => <button key={idx} className="quiet mono"
        title={nodes[idx].Name} onClick={() => choose(idx)}>{label(nodes[idx])}</button>) : <span>—</span>}
    </div>
  </article>
}

function SourceGraph({ nodes, proof }: { nodes: LeanNode[]; proof?: string }) {
  const [active, choose] = useState(() => {
    const target = nodes.findIndex(n => n.Name === proof)
    return target >= 0 ? target : Math.max(0, nodes.findLastIndex(n => n.Kind === 'theorem'))
  })
  const [list, showList] = useState(false)
  const [filter, setFilter] = useState('')
  const count = nodes.reduce((sum, n) => sum + n.Deps.length, 0)
  const visible = nodes.flatMap((n, i) => n.Name.toLowerCase().includes(filter.toLowerCase()) ? [i] : [])
  return <div className="graph-layout">
    <div className="well visual">
      <div className="graph-tools flex items-center justify-between gap-2">
        <span className="mono">{nodes.length} declarations <span>·</span> {count} references</span>
        <button className="quiet square" aria-label={list ? 'Show graph' : 'Find declarations'}
          title={list ? 'Show graph' : 'Find declarations'} onClick={() => showList(!list)}>
          <Icon name={list ? 'graph' : 'list'} />
        </button>
      </div>
      {list ? <div className="node-list">
        <input type="search" aria-label="Find declaration" placeholder="Find a declaration" value={filter}
          onChange={e => setFilter(e.target.value)} />
        <div className="scroll-list">
          {visible.map(i => <button key={i} className="quiet mono" aria-pressed={active === i}
            onClick={() => choose(i)}>{nodes[i].Name}</button>)}
          {visible.length === 0 && <p>No matching declarations.</p>}
        </div>
      </div> : <Diagram nodes={nodes} active={active} choose={choose} />}
    </div>
    <Inspector nodes={nodes} active={active} choose={i => { choose(i); showList(false) }} />
  </div>
}

export function Graph({ archive, archives, select }: {
  archive: Archive; archives: Archive[]; select: (id: string) => void
}) {
  const valid = archive.status !== 'hash_mismatch'
  const graph = useGraph(valid ? archive.opaque_id : '', archive.source_sha256)
  return <section className="plate proof-section">
    <div className="section-head flex items-center justify-between flex-wrap gap-3">
      <h2>Lean Source Reference Graph</h2>
      <div className="proof-controls flex items-center gap-2">
        <div className="selector">
          <select className="key mono" value={archive.opaque_id} aria-label="Proof archive"
            onChange={event => select(event.target.value)}>
            {archives.map(a => <option key={a.opaque_id} value={a.opaque_id}>{a.title}</option>)}
          </select>
          <Icon name="down" />
        </div>
        <ExplorerButton key={archive.opaque_id} archive={archive} />
      </div>
    </div>
    {!valid || graph.isError ? <div className="empty" role="alert">
      <p>Source unavailable. The archive may have changed since indexing.</p>
      {valid && <button className="key" onClick={() => void graph.refetch()}>Retry</button>}
    </div> : graph.isPending ? <div className="empty">Reading Lean sources…</div> :
      graph.data.length ? <SourceGraph key={archive.opaque_id} nodes={graph.data} proof={archive.proof_decl} /> :
        <div className="empty">No source declarations found.</div>}
    <footer className="graph-foot flex flex-wrap items-center justify-between gap-2">
      <span>Source identifiers only. Kernel dependencies are not traced.</span>
      <span className="mono" title={archive.sha256}>{archive.root_id === 'ar' ? 'Challenge.lean' : 'specs.sha256'} · SHA-256 {archive.sha256.slice(0, 12)}…</span>
    </footer>
  </section>
}
