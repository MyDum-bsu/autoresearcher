async ({ url, login, password, run_id, pdf_sha256 }) => {
  let stage = 1
  const fail = () => { document.title = `studio-smoke:fail:${stage}` }
  const timer = setTimeout(fail, 45000)
  const check = ok => { if (!ok) throw new Error('Check failed') }
  async function wait(selector) {
    while (!document.querySelector(selector)) await new Promise(resolve => setTimeout(resolve, 50))
    return document.querySelector(selector)
  }
  try {
    // Exercise the same Server Connect and Sign In forms as a normal launch.
    const server = await wait('input[name=url]')
    const { invoke } = window.__TAURI_INTERNALS__
    server.value = new URL(url).origin + '/./'
    server.form.requestSubmit()
    await wait('form [role=alert]')
    check(await invoke('get_server_config') === null)
    server.value = url
    server.form.requestSubmit()
    stage = 2
    const user = await wait('input[name=login]')
    check((await invoke('get_server_config')).url === new URL(url).origin)
    const { base_url } = await invoke('get_proxy_info')
    check(/^http:\/\/127\.0\.0\.1:\d+\/p\/[a-f0-9]{64}$/.test(base_url))
    const api = (path, init) => fetch(base_url + '/api' + path, {
      credentials: 'omit', redirect: 'error', cache: 'no-store', ...init,
    })
    stage = 3
    user.value = login
    document.querySelector('input[name=password]').value = password
    user.form.requestSubmit()
    await wait('button[aria-label="Run controls"]')
    const me = await (await api('/auth/me')).json()
    check(me.user.role === 'owner' && me.user.login === login && me.csrf_token)
    stage = 4
    const preferences = '/me/preferences'
    const body = JSON.stringify(await (await api(preferences)).json())
    const headers = { 'Content-Type': 'application/json' }
    const denied = await api(preferences, { method: 'PUT', headers, body })
    check(denied.status === 403 && (await denied.json()).error === 'csrf_denied')
    headers['X-CSRF-Token'] = me.csrf_token
    stage = 5
    const stream = new EventSource(base_url + '/api/events')
    await new Promise((resolve, reject) => {
      stream.onerror = reject
      stream.onopen = resolve
    })
    const event = new Promise((resolve, reject) => {
      stream.onerror = reject
      stream.onmessage = e => { if (JSON.parse(e.data).type === 'audit') resolve() }
    })
    stage = 6
    check((await api(preferences, { method: 'PUT', headers, body })).status === 200)
    stage = 7
    await event
    stream.close()
    stage = 8
    const pdf = await api(`/runs/${encodeURIComponent(run_id)}/pdf`)
    check(pdf.ok && pdf.headers.get('Content-Type') === 'application/pdf')
    check(pdf.headers.get('X-Artifact-SHA256') === pdf_sha256)
    const data = await pdf.arrayBuffer()
    check(new TextDecoder().decode(data.slice(0, 5)) === '%PDF-')
    stage = 9
    const hash = await crypto.subtle.digest('SHA-256', data)
    check(Array.from(new Uint8Array(hash), b => b.toString(16).padStart(2, '0')).join('') === pdf_sha256)
    stage = 10
    check((await api('/auth/logout', { method: 'POST', headers, body: '{}' })).status === 204)
    check((await api('/auth/me')).status === 401)
    document.title = 'studio-smoke:pass'
  } catch {
    fail()
  } finally {
    clearTimeout(timer)
  }
}
