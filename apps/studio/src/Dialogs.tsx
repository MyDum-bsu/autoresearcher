import { useState } from 'react'
import { useLive, useTask } from './live'
import { date, type Proposal } from './model'
import { display } from './safety'
import type { Open } from './Studio'
import { accents, applyTheme, contrasts, defaults, presets, tokens, type Preferences } from './theme'
import { Failure } from './ui'

export function Account({ open }: { open: Open }) {
  const { user, api, online } = useLive()
  const task = useTask()
  return <div className="stack">
    <h3>{display(user.login)} · {user.role}</h3><span className="muted">{online ? 'Live updates connected' : 'Reconnecting…'}</span>
    <button className="key" onClick={() => open('Appearance')}>Appearance</button>
    {user.role === 'owner' && <>
      <button className="key" onClick={() => open('Users')}>Manage users</button>
      <button className="key" onClick={() => open('Audit log')}>Audit log</button>
    </>}
    <button className="key" disabled={task.busy} onClick={() => task.run(() => api.logout())}>Sign out</button>
    <Failure error={task.error} />
  </div>
}

export function Appearance({ value, update }: { value: Preferences; update: (p: Preferences) => void }) {
  const { api } = useLive()
  const task = useTask()
  const [saved, setSaved] = useState(false)
  function save(patch: Partial<Preferences>) {
    void task.run(async () => {
      const next = { ...value, ...patch }
      update(next)
      applyTheme(next)
      setSaved(false)
      try {
        await api.change('/me/preferences', next, null, 'PUT')
        setSaved(true)
      } catch (err) {
        update(value)
        throw err
      }
    })
  }
  return <fieldset className="stack appearance" disabled={task.busy}>
    <label>Preset<select value={value.preset} onChange={e => save({ ...defaults, preset: e.target.value as Preferences['preset'] })}>
      {Object.entries(presets).map(([key, name]) => <option key={key} value={key}>{name}</option>)}
    </select></label>
    <label><span className="row">Surface tone<span className="grow" /><output>{value.surface_tone > 0 ? '+' : ''}{value.surface_tone}</output></span>
      <input type="range" aria-label="Surface tone" min={-2} max={2} step={1} value={value.surface_tone}
        onChange={e => save({ surface_tone: e.target.valueAsNumber })} /></label>
    <div>Accent<div className="swatches">
      {accents.map(accent => <button key={accent} aria-pressed={value.accent === accent} onClick={() => save({ accent })}>
        <i style={{ backgroundColor: tokens({ ...value, accent }).accent }} />{accent}
      </button>)}
    </div></div>
    <label>Contrast<select value={value.contrast} onChange={e => save({ contrast: e.target.value as Preferences['contrast'] })}>
      {contrasts.map(name => <option value={name} key={name}>{name[0].toUpperCase() + name.slice(1)}</option>)}
    </select></label>
    <div className="row"><button className="key" onClick={() => save({ ...defaults, preset: value.preset })}>Reset to preset</button>
      <span className="grow" /><span role="status">{task.busy ? 'Saving…' : saved ? 'Saved' : 'Saves automatically'}</span></div>
    <Failure error={task.error} />
  </fieldset>
}

export function Proposals({ items }: { items: Proposal[] }) {
  const { user, api } = useLive()
  const task = useTask()
  return <>
    <form className="stack" onSubmit={e => {
      e.preventDefault()
      const form = e.currentTarget
      const data = Object.fromEntries(new FormData(form))
      void task.run(async () => {
        await api.change('/proposals', data, 'proposals')
        form.reset()
      })
    }}>
      <label>Proposal title<input data-focus name="title" required maxLength={200} /></label>
      <label>Hypothesis<textarea name="body" rows={3} required /></label>
      <button disabled={task.busy} className="primary">Submit proposal</button>
      <Failure error={task.error} />
    </form>
    <h3 className="section-heading">Proposals · {items.length}</h3>
    {items.toReversed().map(p => <article className="entry" key={p.id}>
      <strong>{display(p.title)}</strong><p>{display(p.body)}</p>
      <div className="row"><small>#{p.actor_id} · {date(p.created_at)}</small><span className="grow" />
        {p.promoted ? <span className="ok">Promoted</span> : user.role === 'owner' ? <button className="link" disabled={task.busy}
          onClick={() => task.run(() => api.change(`/proposals/${p.id}/promote`, {}, 'proposals'))}>Promote</button> : 'Proposed'}
      </div>
    </article>)}
  </>
}
