import { useCallback, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type PointerEvent, type ReactNode } from 'react'
import { CircleHelp, Minus, Plus } from 'lucide-react'
import { layout, type Scope } from './graph'
import { nodeEvidence, range, theorem } from './model'
import { display } from './safety'
import { useStudy } from './study'
import { Icon, Select, StatusMark } from './ui'

type Point = { x: number; y: number }
const initial = { x: 0, y: 0, scale: 1 }
const evidence = {
  'Included in verified solution': 'complete', 'Frozen definition': 'missing',
  'Unverified source': 'unverified', 'Contains sorry': 'partial', Barrier: 'barrier',
} as const
const scopes = [
  { value: 'Overview', label: 'Key steps' }, { value: 'Neighbors', label: 'Neighborhood' }, { value: 'All', label: 'All declarations' },
] as const
function GraphKey({ count }: { count: string }) {
  const id = useId()
  return <>
    <Icon label="Graph key" popoverTarget={id} onClick={e => {
      const rect = e.currentTarget.getBoundingClientRect()
      const key = document.getElementById(id)!
      key.style.top = `${rect.bottom + 4}px`
      key.style.left = `${Math.max(8, Math.min(innerWidth - 276, rect.left))}px`
    }}><CircleHelp /></Icon>
    <div className="graph-key" popover="auto" id={id}>
      <strong>{count}</strong>
      <p>Arrows show explicit source references. The Key steps view omits some declarations and edges.</p>
      <div className="row"><span className="legend definition">Definition</span><span className="legend theorem">Theorem</span></div>
      {Object.entries(evidence).map(([label, state]) => <span className="legend" key={label}><StatusMark state={state} />{label}</span>)}
    </div>
  </>
}
const distance = (a: Point, b: Point) => Math.hypot(a.x - b.x, a.y - b.y)
function useCamera() {
  const ref = useRef<SVGSVGElement>(null)
  const [size, resize] = useState({ width: 0, height: 0 })
  const [view, set] = useState(initial)
  const pointers = useRef(new Map<number, Point>())
  const dragged = useRef(false)
  const zoom = useCallback((factor: number, pivot: Point = initial) => {
    set(old => {
      const scale = Math.min(80, Math.max(.35, old.scale * factor))
      const at = (k: 'x' | 'y') => pivot[k] + (old[k] - pivot[k]) * scale / old.scale
      return { scale, x: at('x'), y: at('y') }
    })
  }, [])
  useEffect(() => {
    const svg = ref.current
    if (!svg) return
    const observer = new ResizeObserver(([{ contentRect }]) => resize(contentRect))
    observer.observe(svg)
    function wheel(event: WheelEvent) {
      event.preventDefault()
      if (event.ctrlKey) event.stopPropagation()
      const rect = svg!.getBoundingClientRect()
      zoom(Math.exp(-event.deltaY * .002), { x: event.clientX - rect.left - rect.width / 2, y: event.clientY - rect.top - rect.height / 2 })
    }
    svg.addEventListener('wheel', wheel, { passive: false })
    return () => { observer.disconnect(); svg.removeEventListener('wheel', wheel) }
  }, [zoom])
  function start(e: PointerEvent<SVGSVGElement>) {
    if (e.button !== 0) return
    if (!pointers.current.size) dragged.current = false
    pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY })
  }
  function move(e: PointerEvent<SVGSVGElement>) {
    const before = pointers.current.get(e.pointerId)
    if (!before) return
    const after = { x: e.clientX, y: e.clientY }
    if (!dragged.current && distance(before, after) < 4) return
    e.currentTarget.setPointerCapture(e.pointerId)
    dragged.current = true
    pointers.current.set(e.pointerId, after)
    const other = [...pointers.current.values()].find(point => point !== after)
    if (other) zoom(distance(other, after) / Math.max(1, distance(other, before)))
    else set(v => ({ ...v, x: v.x + after.x - before.x, y: v.y + after.y - before.y }))
  }
  function end(e: PointerEvent<SVGSVGElement>) { pointers.current.delete(e.pointerId) }
  const reset = useCallback(() => set(initial), [])
  return { ref, size, view, zoom, dragged, reset, start, move, end }
}

export function Blueprint({ children }: { children: ReactNode }) {
  const { node, lean, run, jump } = useStudy()
  const [scope, setScope] = useState<Scope>('Overview')
  const [hover, setHover] = useState('')
  const camera = useCamera()
  const { view, size, reset } = camera
  const focused = useRef(node?.id)
  const goal = lean.nodes.find(n => n.id === run.problem?.target_decl) ?? lean.nodes.find(n => n.id === run.problem?.challenge_decl)
  const narrow = size.width < 500
  const graph = useMemo(() => node && layout(lean.nodes, goal, node, scope, narrow), [lean, goal, node, scope, narrow])
  useLayoutEffect(() => {
    // Inspector jumps can target declarations omitted from the overview.
    if (!graph || !node || focused.current === node.id) return
    focused.current = node.id
    if (!graph.vertices.some(v => v.node === node)) setScope('Neighbors')
    reset()
  }, [graph, node, reset])
  if (!graph) return null
  const height = narrow && size.height > 170 ? size.height - 48 : size.height
  const fit = Math.min(size.width / graph.width, height / graph.height, 1)
  const scale = fit * view.scale
  const x = (size.width - graph.width * scale) / 2 + view.x
  const y = (height - graph.height * scale) / 2 + view.y
  const transform = `translate(${x} ${y}) scale(${scale})`
  const active = hover || node?.id
  const count = `${graph.vertices.length} shown · ${lean.nodes.length} total`
  const percent = Math.round(view.scale * 100)
  return <>
    <div className="bar tools">
      <Select<Scope> label="Graph scope" title={count} value={scope} options={scopes} onChange={next => { setScope(next); camera.reset() }} />
      <GraphKey count={count} />{children}
    </div>
    <section className="blueprint" aria-label="Blueprint">
    <svg className="map" ref={camera.ref} aria-label="Theorem dependency graph" onPointerDown={camera.start} onPointerMove={camera.move}
      onPointerUp={camera.end} onPointerCancel={camera.end} onPointerLeave={camera.end}>
      <defs>
        <pattern id="blueprint-grid" patternUnits="userSpaceOnUse" width="24" height="24" patternTransform={transform}>
          <circle cx="12" cy="12" r={1 / Math.max(1, scale)} />
        </pattern>
        {['edge','active'].map(key => <marker id={`${key}-tip`} key={key} markerWidth="8" markerHeight="8" refX="7" refY="4" orient="auto" markerUnits="userSpaceOnUse">
          <path className={`edge ${key}`} d="M1 1L7 4L1 7" />
        </marker>)}
      </defs>
      <rect width="100%" height="100%" fill="url(#blueprint-grid)" pointerEvents="none" />
      <g transform={transform}>
        {graph.edges.map(({ from, to, path }) => {
          const lit = from.node.id === active || to.node.id === active
          return <path key={`${from.node.id}:${to.node.id}`} className={lit ? 'edge active' : 'edge'} d={path} markerEnd={`url(#${lit ? 'active' : 'edge'}-tip)`} />
        })}
        {graph.vertices.map(v => {
          const n = v.node
          const description = nodeEvidence(run, lean, n)
          const label = display(`${n.id} · ${n.file} ${range(n)} · ${description}`)
          const pick = () => { focused.current = n.id; jump(n.id); if (scope === 'Neighbors') reset() }
          const state = evidence[description]
          const kind = v.main ? 'target' : theorem(n) ? 'theorem' : 'definition'
          return <g key={n.id} role="button" tabIndex={0} className={`vertex ${state} ${kind}`} aria-label={label} aria-pressed={node?.id === n.id}
            transform={`translate(${v.x} ${v.y})`} onPointerEnter={() => setHover(n.id)} onPointerLeave={() => setHover('')}
            onFocus={() => setHover(n.id)} onBlur={() => setHover('')}
            onClick={() => { if (!camera.dragged.current) pick() }} onKeyDown={e => {
              if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); pick() }
            }}>
            <title>{label}</title>
            <rect width={v.width} height={v.height} x={-v.width / 2} y={-v.height / 2} rx={kind === 'definition' ? 3 : 8} />
            <g transform={`translate(${-v.width / 2 + 8} -7)`}><StatusMark state={state} /></g>
            {v.main && <text className="target-caption" textAnchor="middle" x="6" y="-3">{theorem(n) ? 'Main theorem' : 'Main target'}</text>}
            <text textAnchor="middle" x="6" y={v.main ? 13 : 4.6}>{display(v.label)}</text>
          </g>
        })}
      </g>
    </svg>
    <div className="zoom">
      {percent !== 100 && <output>{percent}% of fit</output>}
      <Icon label="Zoom out" onClick={() => camera.zoom(.8)}><Minus /></Icon>
      <button onClick={camera.reset} aria-label="Fit canvas">Fit</button>
      <Icon label="Zoom in" onClick={() => camera.zoom(1.25)}><Plus /></Icon>
    </div>
    </section>
  </>
}
