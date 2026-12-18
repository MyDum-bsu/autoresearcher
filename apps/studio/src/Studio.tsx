import { useEffect, useLayoutEffect, useState } from 'react'
import { ChevronDown, Inbox, PanelLeft, PanelRight, Search, SlidersHorizontal, SunMoon, UserRound } from 'lucide-react'
import { useData, useLive } from './live'
import { code, modes, stageNumber, status, two, type Mode, type Proposal, type RunList, type Summary } from './model'
import { applyTheme, type Preferences } from './theme'
import { display } from './safety'
import { Brand, Dialog, Icon, Panel, Pending } from './ui'
import { Account, Appearance, Proposals } from './Dialogs'
import { Admin, AuditLog } from './Owner'
import { Workspace } from './Workspace'

export type Overlay = 'Account' | 'Appearance' | 'Inbox' | 'Run controls' | 'Users' | 'Audit log' | 'Search' | null
export type Open = (overlay: Overlay) => void
const narrow = window.matchMedia('(max-width: 1000px)')

function usePanels() {
  const [compact, setCompact] = useState(narrow.matches)
  const [left, setLeft] = useState(true)
  const [right, setRight] = useState(true)
  const [drawer, setDrawer] = useState<'left' | 'right' | null>(null)
  useEffect(() => {
    const resize = () => { setCompact(narrow.matches); setDrawer(null) }
    narrow.addEventListener('change', resize)
    return () => narrow.removeEventListener('change', resize)
  }, [])
  return {
    compact, left: compact ? drawer === 'left' : left, right: compact ? drawer === 'right' : right,
    toggleLeft: () => compact ? setDrawer(d => d === 'left' ? null : 'left') : setLeft(v => !v),
    toggleRight: () => compact ? setDrawer(d => d === 'right' ? null : 'right') : setRight(v => !v),
    showRight: () => compact ? setDrawer('right') : setRight(true),
    dismiss: () => setDrawer(null),
  }
}
export type Panels = ReturnType<typeof usePanels>

function Sidebar({ runs, selected, choose, panels }: {
  runs: Summary[]; selected?: Summary; choose: (id: string) => void; panels: Panels
}) {
  const { online } = useLive()
  const tracks = [...new Set(runs.map(r => r.track))]
  return <aside className="sidebar" aria-label="Runs">
    <div className="bar"><Brand /><span className="grow" /><Icon label="Collapse sidebar" onClick={panels.toggleLeft}><PanelLeft /></Icon></div>
    <div className="scroll run-list">
      {tracks.map(track => <details key={track} open>
        <summary><ChevronDown />{display(track.replace(/^track(\d+)/i, 'Track $1') || 'Unassigned')}</summary>
        {runs.filter(r => r.track === track).map(run => <button key={run.id} className="run-row" aria-current={run.id === selected?.id}
          title={display(`${run.id} · ${run.title} · ${status(run)}`)} onClick={() => choose(run.id)}>
          <i className={`dot ${status(run).toLowerCase()}`} aria-label={status(run)} />
          <span className="run-caption"><strong>{display(code(run))}</strong><span>{display(run.title || run.id)}</span></span>
          <span className="fraction">{two(stageNumber(run))}/07</span>
        </button>)}
      </details>)}
      {!runs.length && <p className="pad">No runs yet</p>}
    </div>
    <div className="connection" role="status"><i className={`dot ${online ? 'verified' : 'open'}`} />{online ? 'Live' : 'Reconnecting…'}<span className="grow" />{runs.length} runs</div>
  </aside>
}

function Header({ run, open, panels, count }: { run?: Summary; open: Open; panels: Panels; count: number }) {
  const { user } = useLive()
  return <header className="bar mast">
    {!panels.left && <Icon label="Open sidebar" onClick={panels.toggleLeft}><PanelLeft /></Icon>}
    <button className="run-name" onClick={() => open('Search')} title={display(run?.title || 'Choose run')}>
      <strong>{run ? display(code(run)) : 'Research Studio'}</strong><ChevronDown />
    </button>
    <h1>{display(run?.title ?? '')}</h1>
    <Icon label="Search" onClick={() => open('Search')}><Search /></Icon>
    <Icon label="Inbox" onClick={() => open('Inbox')}><Inbox />{count > 0 && <i className="dot open" />}</Icon>
    {user.role === 'owner' && run && <button className="control" aria-label="Run controls" onClick={() => open('Run controls')}><SlidersHorizontal /><span>Controls</span></button>}
    <Icon label="Appearance" onClick={() => open('Appearance')}><SunMoon /></Icon>
    <button className="account" aria-label="Account" title={display(`${user.login} · ${user.role}`)} onClick={() => open('Account')}>
      <UserRound /><strong>{display(user.login)}</strong><span>{user.role}</span><ChevronDown />
    </button>
    {!panels.right && <Icon label="Open inspector" onClick={panels.toggleRight}><PanelRight /></Icon>}
  </header>
}

export function Studio() {
  const { user } = useLive()
  const list = useData<RunList>('/runs', 'runs')
  const proposals = useData<Proposal[]>('/proposals', 'proposals')
  const preference = useData<Preferences>('/me/preferences')
  const [custom, customize] = useState<Preferences>()
  const theme = custom ?? preference.data
  useLayoutEffect(() => { if (theme) applyTheme(theme) }, [theme])
  const panels = usePanels()
  const [overlay, open] = useState<Overlay>(null)
  const [mode, setMode] = useState<Mode>('Split')
  const [id, select] = useState('')
  const runs = list.data?.runs ?? []
  const selected = runs.find(r => r.id === id) ?? runs[0]
  const close = () => open(null)
  function choose(next: string) {
    select(next)
    panels.dismiss()
    close()
  }
  useEffect(() => {
    function action(e: KeyboardEvent) {
      if (e.defaultPrevented || e.altKey || e.isComposing || e.repeat) return
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        if (!document.querySelector('dialog[open]:not(.drawer)')) { panels.dismiss(); open('Search') }
        else if (overlay === 'Search') close()
        return
      }
      if (e.ctrlKey || e.metaKey || overlay || document.querySelector('dialog[open]:not(.drawer)')) return
      if (e.target instanceof Element && e.target.closest('input,select,textarea,[contenteditable]')) return
      if (e.key === '[') panels.toggleLeft()
      if (e.key === ']') panels.toggleRight()
      if (/^[123]$/.test(e.key)) { panels.dismiss(); setMode(modes[Number(e.key) - 1]) }
    }
    window.addEventListener('keydown', action)
    return () => window.removeEventListener('keydown', action)
  })
  const owner = user.role === 'owner'
  return <div className="studio">
    {panels.left && <Panel compact={panels.compact} close={panels.dismiss} title="Runs">
      <Sidebar runs={runs} selected={selected} choose={choose} panels={panels} />
    </Panel>}
    <div className="harness">
      <Header run={selected} open={open} panels={panels} count={proposals.data?.filter(p => !p.promoted).length ?? 0} />
      {!list.data ? <Pending {...list} /> : selected ? <Workspace key={selected.id} id={selected.id} list={list.data}
        panels={panels} choose={choose} mode={mode} setMode={setMode} overlay={overlay} open={open} />
        : <div className="empty">No research runs yet. <button className="link" onClick={() => open('Inbox')}>Propose an idea</button></div>}
    </div>
    {overlay === 'Account' && <Dialog title={overlay} close={close}><Account open={open} /></Dialog>}
    {overlay === 'Appearance' && <Dialog title={overlay} close={close}>
      {theme ? <Appearance value={theme} update={customize} /> : <Pending {...preference} />}
    </Dialog>}
    {overlay === 'Inbox' && <Dialog title={overlay} close={close}>
      {proposals.data ? <Proposals items={proposals.data} /> : <Pending {...proposals} />}
    </Dialog>}
    {owner && overlay === 'Users' && <Dialog title={overlay} close={close}><Admin /></Dialog>}
    {owner && overlay === 'Audit log' && <Dialog title={overlay} close={close}><AuditLog /></Dialog>}
    {overlay === 'Search' && !selected && <Dialog title="Search" close={close}><button onClick={() => open('Inbox')}>Inbox</button></Dialog>}
  </div>
}
