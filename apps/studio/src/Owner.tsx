import { useState } from 'react'
import { useData, useLive, useTask } from './live'
import { publishingLock } from './api'
import { code, date, pretty, restartMessage, runPath, type Audit, type Capabilities, type Role, type Run, type User } from './model'
import { display } from './safety'
import { Failure, Pending, Select } from './ui'

function BudgetForm({ run }: { run: Run }) {
  const { api } = useLive()
  const task = useTask()
  const cap = run.budget_cap
  const current = run.effective_budget
  const [saved, setSaved] = useState(false)
  const valid = current.max_waves > 0 && current.max_wall_minutes > 0 && run.stages[0] === 'complete'
  return <form className="stack section-heading" onChange={() => setSaved(false)} onSubmit={e => {
    e.preventDefault()
    const data = new FormData(e.currentTarget)
    void task.run(async () => {
      await api.change(`${runPath(run.id)}/budget`, {
        max_waves: Number(data.get('waves')), max_wall_minutes: Number(data.get('minutes')),
      }, 'runs', 'PUT')
      setSaved(true)
    })
  }}>
    <h3>Next-launch limits</h3>
    <p>Intake ceiling: {cap.max_waves} waves · {cap.max_wall_minutes} min</p>
    {run.meta?.wall_minutes != null && <p>{run.wall_minutes} min used · Next limit: {current.max_wall_minutes} min</p>}
    <small>Changes apply to the next launch, not an active computation.</small>
    <fieldset disabled={!valid || task.busy} className="row budget" key={`${current.max_waves}-${current.max_wall_minutes}`}>
      <label>Waves<input name="waves" type="number" min={1} max={cap.max_waves} required defaultValue={current.max_waves} /></label>
      <label>Minutes<input name="minutes" type="number" min={1} max={cap.max_wall_minutes} required defaultValue={current.max_wall_minutes} /></label>
      <button className="key">Save next-launch limits</button>
    </fieldset>
    {saved && <span role="status" className="ok">Budget saved</span>}
    <Failure error={task.error} />
  </form>
}

const stageNames: Record<string, string> = { admit: 'Evaluate admission', 'proof-run': 'Start proof', 'paper-run': 'Build paper' }

export function Controls({ run, caps, choose }: { run: Run; caps: Capabilities; choose: (id: string) => void }) {
  const { api } = useLive()
  const task = useTask()
  const [stage, setStage] = useState(caps.stages.find(value => Object.hasOwn(stageNames, value)) ?? 'admit')
  const [confirm, setConfirm] = useState('')
  const [notice, setNotice] = useState('')
  const [child, setChild] = useState('')
  const existing = ['04_proof/wave_state.json','04_proof/run_meta.json','04_proof/guard_state.json','05_verify/audit-receipt.json'].some(path => run.files[path])
  const valid = run.stages[0] === 'complete' && run.integrity_ok
  const enabled = valid && caps.stages.includes(stage) && (stage !== 'proof-run' || run.eligible_for_new_compute)
  const disabled: Record<string, boolean> = {
    start: run.running || !enabled, stop: !run.running, restart: caps.mode === 'readonly' || !(existing ? valid : enabled),
  }
  const confirmation = (action: string) => `${action}:${stage}:${run.running}:${existing}:${valid}:${enabled}`
  function execute(action: string) {
    setNotice('')
    setChild('')
    if (confirm !== confirmation(action)) { setConfirm(confirmation(action)); return }
    void task.run(async () => {
      setConfirm('')
      const result = await api.change<{ run_id: string; requires_admission: boolean }>(
        `${runPath(run.id)}/actions/${action}`, action === 'stop' ? {} : { stage }, 'runs')
      if (result.requires_admission) setChild(result.run_id)
      else setNotice(action === 'stop' ? 'Stopped' : `${stageNames[stage]} · Launch accepted`)
    })
  }
  return <div className="stack run-controls">
    <strong>{display(code(run))} · {run.running === true ? 'Computation active' : 'No active computation'}</strong>
    {run.parent_run_id && <button className="link" onClick={() => choose(run.parent_run_id!)}>Parent: {display(code({ id: run.parent_run_id }))}</button>}
    {caps.mode === 'readonly' ? <>
      <p>Computation is unavailable here. You can still inspect evidence.</p>
      <details><summary>Budget limits</summary><BudgetForm run={run} /></details>
    </> : <>
      <label>Stage<Select label="Stage" value={stage} disabled={task.busy} onChange={value => { setStage(value); setConfirm('') }}
        options={Object.entries(stageNames).map(([value, name]) => ({ value, label: name + (caps.stages.includes(value) ? '' : ' · unavailable') }))} /></label>
      {stage === 'proof-run' && !run.eligible_for_new_compute && <p>Proof unavailable. Check admission, clearance and prior output.</p>}
      <p id="restart-impact" className={run.running === true ? 'warn' : undefined}>{restartMessage(run.running, existing)}</p>
      <div className="row">
        {Object.entries(disabled).map(([name, off]) => <button key={name} className="key" disabled={task.busy || off}
          aria-describedby={name === 'restart' ? 'restart-impact' : undefined} onClick={() => execute(name)}>
          {confirm === confirmation(name) ? `Confirm ${name}` : pretty(name)}
        </button>)}
      </div>
      {child && <button className="link" onClick={() => choose(child)}>Open {display(code({ id: child }))} · requires admission</button>}
      {notice && <span role="status">{notice}</span>}
      <Failure error={task.error} />
      <BudgetForm run={run} />
    </>}
    <p className="section-heading warn">{publishingLock}</p>
  </div>
}

function AccountForm({ account }: { account?: User }) {
  const { api } = useLive()
  const [role, setRole] = useState<Role>(account?.role ?? 'advisor')
  const task = useTask()
  const [saved, setSaved] = useState(false)
  return <form className="stack" onChange={() => setSaved(false)} onSubmit={event => {
    event.preventDefault()
    const form = event.currentTarget
    const data = new FormData(form)
    const password = String(data.get('password'))
    void task.run(async () => {
      if (account) {
        const patch = { role, disabled: data.has('disabled'), password: password || undefined }
        await api.change(`/admin/users/${account.id}`, patch, 'admin', 'PATCH')
        form.querySelector<HTMLInputElement>('input[type=password]')!.value = ''
      } else {
        await api.change('/admin/users', { role, login: data.get('login'), password }, 'admin')
        form.reset()
        setRole('advisor')
      }
      setSaved(true)
    })
  }}>
    {!account && <label>Login<input name="login" autoComplete="off" required maxLength={128} /></label>}
    <label>Role<Select<Role> label="Role" value={role} onChange={setRole}
      options={[{ value: 'advisor', label: 'advisor' }, { value: 'owner', label: 'owner' }]} /></label>
    <label>{account ? 'Change password (optional)' : 'Password'}<input type="password" autoComplete="new-password" name="password" required={!account} placeholder="12–256 bytes" /></label>
    {account && <label className="row"><input type="checkbox" name="disabled" defaultChecked={account.disabled} />Disable account</label>}
    <button className="key" disabled={task.busy}>{account ? 'Update account' : 'Create account'}</button>
    {saved && <span className="ok" role="status">Saved</span>}
    <Failure error={task.error} />
  </form>
}
export function Admin() {
  const list = useData<User[]>('/admin/users', 'admin')
  return <div className="stack">
    <details><summary>New account</summary><AccountForm /></details>
    <p>Role and password changes or disabling an account end its sessions.</p>
    {list.data ? list.data.map(account => <details key={account.id}>
      <summary>{display(account.login)}{account.login.toLowerCase() !== account.role && ` · ${account.role}`}{account.disabled && ' · disabled'}</summary>
      <AccountForm key={`${account.role}:${account.disabled}`} account={account} />
    </details>) : <Pending {...list} />}
  </div>
}
const pageSize = 20
export function AuditLog() {
  const [pages, setPages] = useState([0])
  // The endpoint returns ascending IDs. Peek one record ahead without consuming it.
  const list = useData<Audit[]>(`/audit?after_id=${pages.at(-1)}&limit=${pageSize + 1}`, 'audit')
  if (!list.data) return <Pending {...list} />
  const entries = list.data.slice(0, pageSize)
  return <div className="audit">
    <div className="row"><button className="key" disabled={pages.length < 2} onClick={() => setPages(pages.slice(0, -1))}>Earlier</button>
      <button className="key" disabled={list.data.length <= pageSize} onClick={() => setPages([...pages, entries.at(-1)!.id])}>Later</button>
      <span className="grow" /><button className="link" onClick={list.retry}>Refresh</button></div>
    {entries.map(item => <article key={item.id} className="entry">
      <div className="row"><strong>{item.event === 'hard_red_stop' ? 'Publishing locked' : display(pretty(item.event))}</strong><span className="grow" /><small>{date(item.created_at)}</small></div>
      <code>#{item.id} · Actor {item.actor_id ?? '—'}{item.target_id && ` → #${item.target_id}`} {display(item.run_id ?? '')} {display(item.hint_id ?? '')}</code>
    </article>)}
  </div>
}
