import assert from 'node:assert/strict'
import { randomBytes } from 'node:crypto'
import { appendFileSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { homedir } from 'node:os'
import { join } from 'node:path'
import { chromium } from 'playwright-core'
import { hash, pdfHash, pilotID, target, withPilot } from './pilot.mjs'
import { bundles, button, capture, clean, click, matrix, tab } from './visual.mjs'

const viewport = { width: 1440, height: 900 }
const base = `/api/runs/${pilotID}`
const errors = []
const negatives = []
const visuals = []
const connections = new Map()
const browserPath = process.env.STUDIO_CHROMIUM || join(homedir(), '.cache/ms-playwright/chromium-1259/chrome-linux64/chrome')
const payload = '<img src=x onerror="window.xssProbe=1"><script>window.xssProbe=2</script>'

// Match the exact page, path and HTTP status. A console resource error is
// exempt only for a declared negative; never ignore arbitrary 401s or 403s.
function expectFailure(page, path, status) {
  negatives.push({ page, path, status, http: false, console: false })
}
function expected(page, path, status, field) {
  const match = negatives.find(e => e.page === page && e.status === status && e.path === path && !e[field])
  if (match) match[field] = true
  return Boolean(match)
}
function monitor(page, url) {
  page.setDefaultTimeout(15000)
  page.on('pageerror', e => errors.push(`Page error: ${e.message}`))
  page.on('console', msg => {
    if (msg.type() !== 'error') return
    const status = /Failed to load resource: the server responded with a status of (401|403)\b/.exec(msg.text())
    const path = msg.location().url ? new URL(msg.location().url).pathname : ''
    if (!status || !expected(page, path, Number(status[1]), 'console')) errors.push(`Console: ${path} ${msg.text()}`)
  })
  page.on('response', response => {
    const path = new URL(response.url()).pathname
    const status = response.status()
    if (status >= 400 && !expected(page, path, status, 'http')) errors.push(`${status}: ${path}`)
    if (path === '/api/events' && status === 200) connections.set(page, (connections.get(page) || 0) + 1)
  })
  page.on('request', req => {
    if (/^https?:/.test(req.url()) && new URL(req.url()).origin !== url) errors.push('Nonlocal request')
  })
  page.on('requestfailed', req => {
    const failure = req.failure()?.errorText
    // Route changes deliberately abort stale fetches and EventSource streams.
    if (failure !== 'net::ERR_ABORTED') errors.push(`${failure}: ${new URL(req.url()).pathname}`)
  })
}
const picker = (page, name) => page.getByRole('combobox', { name, exact: true })
async function pick(page, name, option) {
  const trigger = picker(page, name)
  assert.equal(await trigger.getAttribute('aria-haspopup'), 'listbox')
  await trigger.click()
  const menu = page.getByRole('listbox', { name, exact: true })
  const bounds = await menu.boundingBox()
  assert(bounds && bounds.x >= 0 && bounds.x + bounds.width <= page.viewportSize().width && bounds.y >= 0 && bounds.y + bounds.height <= page.viewportSize().height)
  await menu.getByRole('option', { name: option, exact: true }).click()
  await menu.waitFor({ state: 'detached' })
}
async function ready(page) {
  await page.locator('.run-row[aria-current="true"]').filter({ hasText: 'BSU T-1' }).waitFor()
  await page.locator('.source .line[data-line="169"]').waitFor()
  assert.match(await picker(page, 'Declaration').getAttribute('title'), /Solution\.noisy_adr_obstruction_and_chamber_lp · Lines 169–209/)
  await page.locator('.event[data-stage="5"] summary').first().waitFor()
  await page.waitForFunction(() => document.querySelector('.connection')?.textContent.startsWith('Connected'))
  assert(connections.get(page) > 0)
}
async function signIn(browser, env, role) {
  const page = await browser.newPage({ viewport, deviceScaleFactor: 1 })
  monitor(page, env.url)
  await page.addInitScript(() => {
    new MutationObserver(() => {
      if (document.querySelector('select')) console.error('Native select mounted')
      if (document.querySelector('[data-tauri-drag-region],.window-controls,.window-edge')) console.error('Browser acquired desktop chrome')
    }).observe(document, { subtree: true, childList: true })
  })
  expectFailure(page, '/api/auth/me', 401)
  await page.goto(env.url)
  await button(page, 'Sign in').waitFor()
  await capture(page, `sign-in-${role}`)
  const user = env.accounts[role]
  await page.getByLabel('Login').fill(user.login)
  if (role === 'owner') {
    expectFailure(page, '/api/auth/login', 401)
    await page.getByLabel('Password').fill('invalid-password')
    await click(page, 'Sign in')
    await page.getByRole('alert').filter({ hasText: 'Incorrect login or password.' }).waitFor()
  }
  await page.getByLabel('Password').fill(user.password)
  await click(page, 'Sign in')
  await ready(page)
  const valid = (await page.context().cookies()).some(c => c.name === 'studio_session' && c.secure && c.httpOnly && c.sameSite === 'Lax')
  assert(valid, 'Expected HttpOnly, Secure, SameSite=Lax session')
  assert.equal(await button(page, 'Run controls').count(), role === 'owner' ? 1 : 0)
  assert.equal(await page.locator('html').getAttribute('data-preset'), 'dark')
  assert.equal(await page.locator('.mast [aria-label="Appearance"],.mast [aria-label="Settings"],select').count(), 0)
  assert.equal(await page.locator('.sidebar [aria-label="Settings"]').count(), 1)
  assert.equal(await page.locator('.account strong').innerText(), user.login)
  if (role === 'owner') {
    assert.equal(await page.locator('.account').textContent(), 'owner')
    assert.equal(await page.locator('.account').getAttribute('title'), 'owner')
  }
  const prefs = (await api(page, '/api/me/preferences')).body
  assert.deepEqual(prefs, { preset: 'dark', accent: 'neutral', contrast: 'standard', surface_tone: 0, custom_themes: [] })
  return page
}
async function api(page, path, method = 'GET', data) {
  return page.evaluate(async ({ path, method, data }) => {
    const headers = {}
    if (method !== 'GET') {
      headers['X-CSRF-Token'] = (await (await fetch('/api/auth/me')).json()).csrf_token
      headers['Content-Type'] = 'application/json'
    }
    const res = await fetch(path, { method, headers, body: JSON.stringify(data) })
    return { status: res.status, body: await res.json() }
  }, { path, method, data })
}
async function denied(page, path, method, code) {
  expectFailure(page, path, 403)
  const result = await api(page, path, method, method === 'GET' ? undefined : {})
  assert.equal(result.status, 403, path)
  assert.equal(result.body.error, code, path)
}
async function security(owner, advisor) {
  for (const [path, method] of [
    ['/api/proposals/1/promote','POST'], [`${base}/actions/start`,'POST'], [`${base}/actions/stop`,'POST'],
    [`${base}/actions/restart`,'POST'], [`${base}/budget`,'PUT'], ['/api/admin/users','GET'],
    ['/api/admin/users','POST'], ['/api/admin/users/1','PATCH'], ['/api/audit','GET'],
  ]) await denied(advisor, path, method, 'rbac_denied')
  for (const page of [owner,advisor]) await denied(page, `${base}/actions/publish`, 'POST', 'hard_red_stop')
  const { body: log } = await api(owner, '/api/audit')
  assert.equal(log.filter(e => e.event === 'rbac_denied').length, 9)
  assert.equal(log.filter(e => e.event === 'hard_red_stop').length, 2)
  assert(!/password_hash|csrf_token|studio_session/.test(JSON.stringify(log)))
  await click(advisor, 'Account')
  assert.deepEqual(await advisor.locator('.settings-tabs button').allTextContents(), ['Appearance','Account'])
  for (const name of ['Administration','Users','Audit']) assert.equal(await button(advisor, name).count(), 0)
  await click(advisor, 'Close')
}
async function preference(page, operation) {
  const [response] = await Promise.all([
    page.waitForResponse(r => r.url().endsWith('/api/me/preferences') && r.request().method() === 'PUT'),
    operation(),
  ])
  assert.equal(response.status(), 200)
  await page.getByRole('status').filter({ hasText: 'Saved' }).waitFor()
}
async function customTheme(page, dialog) {
  await capture(page, 'appearance')
  await page.setViewportSize({ width: 390, height: 844 })
  await picker(page, 'Contrast').click()
  await capture(page, 'settings-mobile')
  await page.keyboard.press('Escape')
  assert(await dialog.isVisible())
  await page.setViewportSize(viewport)
  assert.deepEqual(await dialog.locator('.settings-tabs button').allTextContents(), ['Appearance','Account','Administration'])
  assert.deepEqual(await dialog.locator('.modes button').allTextContents(), ['Dark','Light'])
  assert.deepEqual(await dialog.locator('.swatches button').allTextContents(), ['Neutral','Warm Stone','Ochre','Slate','Terracotta','Sage'])
  await dialog.getByText('Surface brightness · Default', { exact: true }).waitFor()
  assert.equal(await dialog.locator('.theme-preview pre').evaluate(el => el.textContent.split('\n').length), 2)
  assert.equal(await dialog.getByLabel('Custom accent').count(), 0)
  assert.equal(await dialog.getByLabel('Theme name').count(), 0)
  await preference(page, () => dialog.getByRole('slider', { name: 'Surface brightness' }).press('ArrowRight'))
  await preference(page, () => click(dialog, 'Sage'))
  const contrast = picker(page, 'Contrast')
  await contrast.press('ArrowDown')
  await page.getByRole('listbox').waitFor()
  await contrast.press('Escape')
  assert.equal(await contrast.getAttribute('aria-expanded'), 'false')
  assert.equal(await contrast.innerText(), 'Standard')
  await contrast.click()
  await page.getByRole('heading', { name: 'Settings' }).click()
  assert.equal(await contrast.getAttribute('aria-expanded'), 'false')
  await contrast.press('ArrowUp')
  await contrast.press('ArrowUp')
  await preference(page, () => contrast.press('Enter'))
  const read = async () => (await api(page, '/api/me/preferences')).body
  assert.deepEqual(await read(), { preset: 'dark', contrast: 'crisp', surface_tone: 1, accent: 'sage', custom_themes: [] })
  await click(dialog, 'Custom color…')
  await dialog.getByLabel('Custom accent').fill('#12XX')
  assert(await button(dialog, 'Apply hex').isDisabled())
  await dialog.getByLabel('Custom accent').fill('#C3BEC4')
  await preference(page, () => click(dialog, 'Apply hex'))
  await click(dialog, 'Save current theme…')
  await dialog.getByLabel('Theme name').fill('Late evening')
  await preference(page, () => click(dialog, 'Save as custom theme'))
  const saved = await read(), id = saved.active_theme_id
  assert(id)
  assert.deepEqual(saved.custom_themes, [{ id, name: 'Late evening', base: 'dark', surface_tone: 1, contrast: 'crisp', accent: '#C3BEC4' }])
  await preference(page, () => click(dialog, 'Light'))
  const switched = { preset: 'light', contrast: 'crisp', surface_tone: 1, accent: '#C3BEC4', custom_themes: saved.custom_themes }
  assert.deepEqual(await read(), switched)
  await page.reload()
  await ready(page)
  assert.deepEqual(await read(), switched)
  await click(page, 'Settings')
  await preference(page, () => click(dialog, 'Late evening'))
  assert.deepEqual(await read(), saved)
  await page.reload()
  await ready(page)
  await page.waitForFunction(() => getComputedStyle(document.documentElement).getPropertyValue('--accent') === '#C3BEC4')
  await click(page, 'Settings')
  assert.equal(await button(dialog, 'Late evening').getAttribute('aria-pressed'), 'true')
  assert.equal(await contrast.innerText(), 'Crisp')
  await capture(page, 'custom-theme')
  await click(dialog, 'Delete Late evening')
  await preference(page, () => click(dialog, 'Delete'))
  assert.deepEqual((await read()).custom_themes, [])
  await preference(page, () => click(dialog, 'Reset appearance'))
  assert.deepEqual(await read(), { preset: 'dark', contrast: 'standard', surface_tone: 0, accent: 'neutral', custom_themes: [] })
  console.log('Settings: keyboard listbox, custom hex, create, switch, reload, restore and delete passed')
}
async function warm(page, role) {
  await click(page, 'Settings')
  const dialog = page.getByRole('dialog', { name: 'Settings' })
  if (role === 'owner') await customTheme(page, dialog)
  await preference(page, () => click(dialog, 'Light'))
  await page.locator('html[data-preset="light"]').waitFor()
  await page.reload()
  await ready(page)
  await page.locator('html[data-preset="light"]').waitFor()
  assert.deepEqual((await api(page, '/api/me/preferences')).body, { preset: 'light', surface_tone: 0, accent: 'neutral', contrast: 'standard', custom_themes: [] })
}
const separator = (page, name) => page.getByRole('separator', { name: `Resize ${name}`, exact: true })
async function drag(page, handle, delta) {
  const row = await handle.getAttribute('aria-orientation') === 'horizontal'
  assert.equal(await handle.evaluate(el => el.tabIndex), 0)
  assert.equal(await handle.evaluate(el => getComputedStyle(el).cursor), row ? 'row-resize' : 'col-resize')
  const box = await handle.boundingBox()
  assert.equal(row ? box.height : box.width, 7)
  const x = box.x + box.width / 2, y = box.y + box.height / 2
  await page.mouse.move(x, y)
  await page.mouse.down()
  assert.deepEqual(await page.evaluate(() => [document.body.dataset.resizing, getComputedStyle(document.body).userSelect]),
    [row ? 'row' : 'col', 'none'])
  const pdf = page.locator('.pdf iframe')
  if (await pdf.count()) assert.equal(await pdf.evaluate(el => getComputedStyle(el).pointerEvents), 'none')
  await page.mouse.move(x + (row ? 0 : delta), y + (row ? delta : 0), { steps: 6 })
  await page.mouse.up()
  assert.equal(await page.locator('[data-resizing]').count(), 0)
  if (await pdf.count()) assert.equal(await pdf.evaluate(el => getComputedStyle(el).pointerEvents), 'auto')
}
async function checkPanes(page, left, right, ratio = .55) {
  await clean(page, `panes ${left}/${right}/${ratio}`)
  const [sidebar, workspace, inspector, blueprint, journal, tools] = await Promise.all(
    ['sidebar','workspace','inspector','blueprint','journal','tools'].map(name => page.locator(`.${name}`).boundingBox()))
  assert.deepEqual([sidebar.width, inspector.width], [left, right])
  assert.equal(workspace.width, page.viewportSize().width - left - right)
  assert(workspace.width >= 360)
  const height = workspace.height - tools.height
  assert(Math.abs(blueprint.height - height * ratio) < 1)
  assert(Math.abs(journal.height - height * (1 - ratio)) < 1)
  assert((await page.locator('.map').boundingBox()).height > 0)
  assert(await page.locator('.workspace,.blueprint,.zoom,.tools').evaluateAll(nodes => nodes.every(el =>
    el.scrollHeight <= el.clientHeight + 1 && el.scrollWidth <= el.clientWidth + 1)), 'Pane content overflow')
  assert.deepEqual(await page.getByRole('separator').evaluateAll(items => items.map(el => Number(el.getAttribute('aria-valuenow')))),
    [left, Math.round(ratio * 100), right])
}
async function resizePanes(page) {
  const left = separator(page, 'sidebar'), right = separator(page, 'inspector'), row = separator(page, 'blueprint and worklog')
  await checkPanes(page, 240, 380)
  await drag(page, left, 100)
  await checkPanes(page, 340, 380)
  await drag(page, left, -200)
  await checkPanes(page, 180, 380)
  await left.dblclick()
  await checkPanes(page, 240, 380)
  await drag(page, right, -500)
  await checkPanes(page, 240, 760)
  assert.equal(await button(page, 'Wrap').getAttribute('aria-pressed'), 'false')
  await drag(page, right, 240)
  await checkPanes(page, 240, 520)
  assert.equal(await button(page, 'Wrap').getAttribute('aria-pressed'), 'false')
  await drag(page, right, 1)
  // Pointer drag finishes one pixel below the width threshold.
  await checkPanes(page, 240, 519)
  assert.equal(await button(page, 'Wrap').getAttribute('aria-pressed'), 'true')
  await drag(page, right, 320)
  await checkPanes(page, 240, 280)
  await right.dblclick()
  await checkPanes(page, 240, 380)
  const span = (await page.locator('.blueprint').boundingBox()).height + (await page.locator('.journal').boundingBox()).height
  await drag(page, row, 100)
  await checkPanes(page, 240, 380, .55 + 100 / span)
  await drag(page, row, -360)
  await checkPanes(page, 240, 380, .25)
  await drag(page, row, 500)
  await checkPanes(page, 240, 380, .80)
  await row.dblclick()
  await checkPanes(page, 240, 380)
  await left.press('ArrowRight')
  await right.press('ArrowLeft')
  await row.press('ArrowUp')
  await checkPanes(page, 256, 396, .52)
  for (const handle of [left, right, row]) await handle.press('Home')
  await checkPanes(page, 240, 380)
  await drag(page, left, 300)
  await drag(page, right, -500)
  await checkPanes(page, 420, 660)
  await page.setViewportSize({ width: 1001, height: 720 })
  await checkPanes(page, 361, 280)
  await page.setViewportSize({ width: 1000, height: 720 })
  await page.locator('.splitter').first().waitFor({ state: 'detached' })
  for (const name of ['sidebar', 'inspector']) {
    await click(page, `Open ${name}`)
    assert.equal(await page.getByRole('separator').count(), 0)
    await click(page, `Collapse ${name}`)
  }
  await page.setViewportSize(viewport)
  await left.waitFor()
  await checkPanes(page, 420, 660)
  await page.setViewportSize({ width: 1001, height: 480 })
  await checkPanes(page, 361, 280)
  await drag(page, row, -120)
  await checkPanes(page, 361, 280, .25)
  await right.dblclick()
  await checkPanes(page, 261, 380, .25)
  await left.dblclick()
  await row.dblclick()
  await row.hover()
  await page.mouse.down()
  await page.keyboard.press('2')
  await page.locator('.workspace.graph').waitFor()
  await page.mouse.up()
  assert.equal(await page.locator('[data-resizing]').count(), 0)
  await page.keyboard.press('1')
  await page.setViewportSize(viewport)
  await checkPanes(page, 240, 380)
  assert.deepEqual(errors, [])
  console.log('Splitters: pointer, bounds, viewport clamp, drawers, double-click, keyboard and Home passed')
}

async function leanPreview(page) {
  const declaration = picker(page, 'Declaration')
  assert.equal(await declaration.innerText(), 'Main.lean › exactIff')
  assert.match(await declaration.getAttribute('title'), /Lines 150–159/)
  await pick(page, 'Declaration', 'Challenge.lean › vADR')
  await declaration.press('Enter')
  const filter = page.getByRole('searchbox', { name: 'Search declaration' })
  await filter.fill('exactIff')
  assert.equal(await page.getByRole('option').count(), 1)
  assert.equal(await page.locator('.picker-menu .kind').innerText(), 'theorem')
  await filter.press('Enter')
  const lines = page.locator('.source .line')
  const wrap = button(page, 'Wrap')
  assert.equal(await lines.count(), 10)
  assert.equal(await lines.locator('i').count(), 10)
  assert.equal(await wrap.getAttribute('aria-pressed'), 'true')
  assert.equal(await page.locator('.source-scroll').evaluate(el => getComputedStyle(el).maxHeight), 'none')
  const first = lines.first().locator('code')
  const style = await first.evaluate(el => {
    const css = getComputedStyle(el)
    return [css.fontSize,css.lineHeight,css.fontVariantLigatures,css.fontFamily,css.getPropertyValue('--indent'),el.offsetHeight]
  })
  assert.deepEqual(style.slice(0,3), ['13px','20px','none'])
  assert.match(style[3], /JetBrains Mono Variable/)
  assert.equal(style[4], '2ch')
  assert(style[5] > 20)
  assert.equal(await lines.nth(1).locator('code').evaluate(el => el.style.getPropertyValue('--indent')), '6ch')
  const lean = (await api(page, `${base}/lean`)).body
  const original = lean.sources['Solution/Main.lean'].split('\n').slice(149, 159).join('\n')
  assert.equal((await lines.locator('code').allTextContents()).join('\n'), original)
  await page.bringToFront()
  await page.context().grantPermissions(['clipboard-read','clipboard-write'])
  await click(page, 'Copy')
  await page.getByText('Copied', { exact: true }).waitFor()
  assert.equal(await page.evaluate(() => navigator.clipboard.readText()), original)
  await pick(page, 'Source range', 'Copy location')
  assert.equal(await page.evaluate(() => navigator.clipboard.readText()), 'Solution/Main.lean:150–159')
  assert.equal(await picker(page, 'Source range').innerText(), 'Excerpt')
  const ref = page.locator('.lean-ref').first()
  const decoration = () => ref.evaluate(el => getComputedStyle(el).textDecorationLine)
  assert.equal(await decoration(), 'none')
  await ref.hover()
  assert.equal(await decoration(), 'underline')
  assert.doesNotMatch(await page.locator('.dependencies').innerText(), /Proof target|Solution\.|thm:/)
  await page.getByText('Uses 4 declarations').click()
  assert.equal(await page.locator('.dependencies details .link').count(), 4)
  await page.getByText('Uses 4 declarations').click()
  assert.equal(await button(page, 'Used by main theorem →').getAttribute('title'), target)
  await click(page, 'Supports: Exactness, transition, and separation →')
  await page.getByText('This proof uses exactIff.').waitFor()
  await click(page, 'Open formal proof →')
  await page.locator('.line[data-line="169"]').waitFor()
  await pick(page, 'Declaration', 'Main.lean › exactIff')
  await click(page, 'Used by main theorem →')
  await page.locator('.line[data-line="169"]').waitFor()
  await pick(page, 'Declaration', 'Main.lean › exactIff')
  await pick(page, 'Source range', 'Full file')
  assert(await lines.count() > 200)
  assert.equal(await page.locator('.line.selected').count(), 10)
  // Native range copy must preserve blank lines, unlike a DOM textContent comparison.
  await page.locator('.lines').evaluate(el => {
    const range = document.createRange()
    range.selectNodeContents(el)
    getSelection().removeAllRanges()
    getSelection().addRange(range)
  })
  await page.keyboard.press('Control+c')
  assert.equal(hash(await page.evaluate(() => navigator.clipboard.readText())), lean.file_digests['Solution/Main.lean'])
  await page.evaluate(() => getSelection().removeAllRanges())
  await pick(page, 'Source range', 'Excerpt')
  await click(page, 'Focus Lean')
  assert((await page.locator('.inspector').boundingBox()).width > 1000)
  assert.equal(await wrap.getAttribute('aria-pressed'), 'false')
  await page.keyboard.press('Escape')
  await page.locator('.lines.wrap').waitFor()
  assert.equal((await page.locator('.inspector').boundingBox()).width, 380)
  await wrap.click()
  await page.locator('.source.more-code').waitFor()
  await page.locator('.source-scroll').evaluate(el => { el.scrollLeft = el.scrollWidth })
  await page.locator('.source.more-code').waitFor({ state: 'detached' })
  await wrap.click()
  await click(page, 'Focus Lean')
  assert.equal(await wrap.getAttribute('aria-pressed'), 'true')
  await click(page, 'Exit focus')
  await capture(page, 'lean-preview')
}

async function graph(page) {
  for (const key of ['[',']']) {
    const selector = key === '[' ? '.sidebar' : '.inspector'
    await page.keyboard.press(key)
    await page.locator(selector).waitFor({ state: 'detached' })
    assert.equal(await separator(page, selector.slice(1)).count(), 0)
    await page.keyboard.press(key)
    await page.locator(selector).waitFor()
  }
  await click(page, 'Search runs and commands')
  await page.getByRole('dialog').getByText('5 runs', { exact: true }).waitFor()
  await page.keyboard.press('Escape')
  await page.keyboard.press('Control+k')
  const search = page.getByLabel('Search commands')
  await search.fill('exactIff')
  await search.press('Enter')
  await page.keyboard.press('2')
  await page.locator('.workspace.graph').waitFor()
  assert.equal(await separator(page, 'blueprint and worklog').count(), 0)
  const scope = name => pick(page, 'Graph scope', name)
  await scope('All declarations')
  assert.equal(await page.locator('.map .vertex').count(), 20)
  assert.equal(await page.locator('.map g > path.edge').count(), 54)
  assert.equal(await page.locator('.map [aria-label^="Challenge.vADR "] rect').getAttribute('rx'), '3')
  assert.equal(await page.locator('.map [aria-label^="Challenge.vADR "] rect').getAttribute('height'), '30')
  assert.match(await page.locator('.map [aria-label^="Challenge.vADR "] title').textContent(), /Frozen definition/)
  assert.equal(await page.locator('.map [aria-label^="Challenge.vADR "]').evaluate(el => el.classList.contains('definition')), true)
  assert.equal(await page.locator('.map .def-mark').count(), 0)
  assert.equal(await page.locator('.map [aria-label^="Solution.exactIff "] rect').getAttribute('rx'), '8')
  assert.equal(await page.locator('.map [aria-label^="Solution.exactIff "] rect').getAttribute('height'), '32')
  assert.match(await page.locator('.map [aria-label^="Solution.exactIff "] title').textContent(), /Included in verified solution/)
  assert.equal(await page.locator('.target .target-caption').textContent(), 'Main theorem')
  assert.equal(await page.locator('.target rect').getAttribute('height'), '42')
  assert.equal(await page.locator('.target rect').getAttribute('rx'), '8')
  assert(!((await page.locator('.target text').allTextContents()).join('')).includes(target))
  assert(!await page.locator('.graph-key').isVisible())
  await click(page, 'Graph key')
  await page.getByText('20 shown · 20 total').waitFor()
  assert.deepEqual(await page.locator('.legend').allTextContents(), ['Definition','Theorem','Included in verified solution','Frozen definition','Unverified source','Contains sorry','Barrier'])
  await page.keyboard.press('Escape')
  assert(!await page.locator('.graph-key').isVisible())
  await scope('Key steps')
  assert.equal(await page.locator('.zoom output,.node-status').count(), 0)
  await click(page, 'Zoom in')
  assert.equal(await page.locator('.zoom output').innerText(), '125% of fit')
  const map = await page.locator('.map').boundingBox()
  const root = page.locator('.map > g')
  const before = await root.getAttribute('transform')
  await page.mouse.move(map.x + 14, map.y + 5)
  await page.mouse.down()
  await page.mouse.move(map.x + 47, map.y + 28, { steps: 5 })
  await page.mouse.up()
  assert.notEqual(await root.getAttribute('transform'), before)
  await click(page, 'Fit canvas')
  await page.locator('.map [aria-label^="Challenge.vADR "]').click()
  assert.equal(await picker(page, 'Declaration').innerText(), 'Challenge.lean › vADR')
  await page.locator('.map [aria-label^="Solution.exactIff "]').click()
  await scope('Neighborhood')
  assert.equal(await page.locator('.vertex').count(), 6)
  await scope('Key steps')
  await leanPreview(page)
  await page.keyboard.press('3')
  await page.locator('.workspace.worklog').waitFor()
  assert.equal(await separator(page, 'blueprint and worklog').count(), 0)
  await page.locator('.event[data-stage="4"] > summary').click()
  await page.getByText('Challenge vs Solution', { exact: true }).click()
  assert.equal(await page.locator('.compare pre').count(), 2)
  await clean(page, 'worklog comparison')
  await page.keyboard.press('1')
  await page.locator('.workspace.split').waitFor()
  await page.locator('.stage-rail button').nth(5).click()
  await page.locator('.event[data-stage="6"][open]').waitFor()
  assert.equal(await page.locator('.stage-rail button[aria-pressed="true"]').evaluate(el => getComputedStyle(el).borderBottomWidth), '1px')
  await page.locator('.stage-rail nav button').nth(2).click()
  await page.getByText('35 cases checked · 0 counterexamples').waitFor()
  await page.getByText(/Admission score: 32\/40/).waitFor()
  await page.locator('.stage-rail nav button').nth(4).click()
  const verification = page.locator('.event[data-stage="5"]')
  await verification.getByText('Standard axioms only · 3').click()
  await verification.getByText('Classical.choice').waitFor()
  assert.match(await verification.locator('time').getAttribute('title'), /^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d UTC$/)
  assert.equal(await verification.locator('time').evaluate(el => el.tabIndex), 0)
  await click(verification, 'View verification →')
  await page.locator('.statement .katex').first().waitFor()
  await page.getByText('This proof uses exactIff.').waitFor()
  await page.getByText('2 of 3').waitFor()
  await click(page, 'Previous claim')
  await page.getByText('1 of 3').waitFor()
  await click(page, 'Next claim')
  assert.equal(await picker(page, 'Claim').innerText(), 'Exactness, transition, and separation')
  assert.doesNotMatch(await page.locator('.claim-map').innerText(), /thm:|claim_map\.json/)
  await capture(page, 'claim-map')
  await page.locator('.claim-map').getByText('Source & provenance').click()
  await page.getByText('thm:transition', { exact: true }).waitFor()
  assert.equal(await button(page, 'Read theorem in paper →').getAttribute('title'), 'paper.tex · L219–231')
  await click(page, 'Read theorem in paper →')
  await page.locator('.tex .selected').first().waitFor()
  assert.equal(await page.locator('.tex .selected').count(), 13)
  await clean(page, 'paper.tex')
}
async function documents(page) {
  const document = name => pick(page, 'Document', name)
  await document('Defense brief · RU')
  await page.locator('.prose .katex').first().waitFor()
  const math = await page.locator('.prose .katex').count()
  assert(math > 50)
  assert.equal(await page.locator('.katex-error,.math-fallback').count(), 0)
  await click(page, 'Expand reader')
  await page.locator('.wide .prose .katex').first().waitFor()
  await capture(page, 'defense-ru')
  await click(page, 'Close')
  for (const file of ['Formal review','Referee report']) {
    await document(file)
    await page.locator('.paper-scroll .prose').waitFor()
    await clean(page, file)
  }
  await document('Manuscript')
  const frame = page.locator('.pdf iframe')
  await frame.waitFor()
  const src = await frame.getAttribute('src')
  assert(src.startsWith('blob:'))
  assert.equal(await page.getByRole('link', { name: 'Open in new tab' }).getAttribute('href'), src.split('#')[0])
  assert.equal(await page.locator('a[download]').getAttribute('download'), 'paper.pdf')
  // The gateway permits blob frames, not blob fetches. Verify the bytes via
  // the same download action that is offered when a PDF plugin is missing.
  const [download] = await Promise.all([page.waitForEvent('download'), page.getByText('Download PDF').click()])
  assert.equal(hash(readFileSync(await download.path())), pdfHash)
  await page.waitForFunction(() => document.querySelector('.pdf iframe')?.contentDocument?.contentType === 'application/pdf')
  let painted = false
  for (let n = 0; n < 15 && !painted; n++) {
    const png = await frame.screenshot()
    painted = await page.evaluate(async bytes => {
      const img = new Image()
      img.src = 'data:image/png;base64,' + bytes
      await img.decode()
      const ctx = new OffscreenCanvas(img.width, img.height).getContext('2d')
      ctx.drawImage(img, 0, 0)
      const data = ctx.getImageData(40, 110, img.width - 80, 250).data
      let white = 0, dark = 0
      for (let i = 0; i < data.length; i += 4) {
        if (data[i] > 245) white++
        if (data[i] < 190) dark++
      }
      return white > data.length / 8 && dark > 500
    }, png.toString('base64'))
  }
  assert(painted, 'PDF page did not paint both paper and ink')
  await capture(page, 'paper-pdf')
  const right = separator(page, 'inspector')
  await drag(page, right, 80)
  await checkPanes(page, 240, 300)
  await right.dblclick()
  await checkPanes(page, 240, 380)
  console.log(`Defense: ${math} KaTeX expressions; PDF Blob SHA-256 matched, drag across iframe passed`)
  await document('Defense brief · RU')
  await page.locator('.prose .katex').first().waitFor()
  await click(page, 'Annotate document')
}

async function collaborate(owner, advisor, runs) {
  await tab(owner, 'Notes')
  await click(advisor, 'Annotate declaration')
  await pick(advisor, 'Anchor', 'Main.lean › exactIff')
  await advisor.getByText('Notes on this theorem').waitFor()
  assert.doesNotMatch(await advisor.locator('.notes').innerText(), /[a-f\d]{12}|hints\.jsonl/)
  await advisor.getByLabel('Annotation', { exact: true }).fill(`Check the converse. ${payload}`)
  await click(advisor, 'Add annotation')
  await owner.locator('.annotation').filter({ hasText: 'Check the converse.' }).waitFor()
  const notes = (await api(owner, `${base}/annotations`)).body
  assert(notes.some(n => n.anchor.endsWith('#Solution.exactIff') && n.body.includes(payload)))
  await owner.getByLabel('Annotation', { exact: true }).fill('Check this edition.')
  await click(owner, 'Add annotation')
  await advisor.locator('.annotation').filter({ hasText: 'Check this edition.' }).waitFor()
  for (const page of [owner,advisor]) {
    await click(page, 'Hint')
    assert.doesNotMatch(await page.locator('.notes').innerText(), /hints\.jsonl|0 events/)
  }
  const body = `Compare the two boundary values. ${payload}`
  await advisor.getByLabel('Hint', { exact: true }).fill(body)
  const [outbound] = await Promise.all([
    advisor.waitForRequest(r => r.method() === 'POST' && r.url().endsWith('/hints')),
    click(advisor, 'Send hint'),
  ])
  const { idempotency_key: key } = outbound.postDataJSON()
  assert.match(key, /^[a-f\d]{8}-(?:[a-f\d]{4})-4[a-f\d]{3}-[89ab][a-f\d]{3}-[a-f\d]{12}$/i)
  const hintsPath = join(runs, pilotID, 'hints.jsonl')
  await owner.locator('.hint').filter({ hasText: body }).waitFor()
  const hintID = 'h_' + hash(`${pilotID}:test-advisor:${key}`).slice(0, 24)
  const events = readFileSync(hintsPath, 'utf8').trim().split('\n').map(line => JSON.parse(line)).filter(e => e.hint_id === hintID)
  assert.equal(events.length, 1)
  assert.equal(events[0].body, body)
  assert.equal(events[0].status, 'queued')
  await owner.locator('.notes summary').filter({ hasText: 'Delivery history' }).click()
  await owner.locator('.notes pre').filter({ hasText: hintID }).waitFor()
  await clean(owner, 'raw hints')
  for (const page of [owner,advisor]) await click(page, 'Verdict')
  await pick(advisor, 'Review stage', 'Stage 07 · Referee')
  assert(await button(advisor, 'Record verdict').isDisabled())
  await pick(advisor, 'Decision', 'Approve')
  await advisor.getByLabel('Review comments').fill('Stage seven checked.')
  await click(advisor, 'Record verdict')
  await owner.locator('.verdict').filter({ hasText: 'Stage 07 · Approve' }).waitFor()
  const disclaimer = owner.getByText('Scientific verdict only · Publication locked', { exact: true })
  await disclaimer.waitFor()
  assert.match(await disclaimer.getAttribute('title'), /Does not set attested or authorize external publication/)
  assert.equal(await owner.locator('.verdict .warn').count(), 0)
  await clean(advisor, 'annotations and review')
  // Exercise the filesystem watcher with external lifecycle records on the
  // disposable copy. No proof process is launched by this browser audit.
  await click(owner, 'Hint')
  for (const status of ['delivered','acknowledged']) {
    const event = { hint_id: hintID, status, wave: 1, ts_utc: new Date().toISOString() }
    appendFileSync(hintsPath, JSON.stringify(event) + '\n')
    await owner.locator('.hint .row').getByText(status, { exact: true }).waitFor()
  }
  await click(owner, 'Note')
  appendFileSync(join(runs, pilotID, '07_referee/DEFENSE_RU.md'), `\n\n${payload}\n`)
  await owner.locator('.annotation').filter({ hasText: 'Check this edition.' }).getByText('Stale').waitFor()
  await advisor.locator('.verdict').getByText('Superseded').waitFor()
  await tab(advisor, 'Paper')
  await advisor.locator('.prose').filter({ hasText: payload }).waitFor()
  await clean(advisor, 'untrusted Markdown')
  await click(owner, 'Inbox')
  await click(advisor, 'Inbox')
  await advisor.getByLabel('Proposal title').fill('A uniform bound')
  await advisor.getByLabel('Hypothesis').fill(`Does the estimate extend? ${payload}`)
  await click(advisor, 'Submit proposal')
  await owner.getByText('A uniform bound', { exact: true }).waitFor()
  await clean(owner, 'inbox')
  assert.equal(await button(advisor, 'Promote proposal').count(), 0)
  await click(owner, 'Promote proposal')
  await owner.getByText(/Does not start computation/).waitFor()
  assert(!(await api(advisor, '/api/proposals')).body[0].promoted)
  await click(owner, 'Confirm promotion')
  await advisor.getByText('Promoted', { exact: true }).waitFor()
  for (const page of [owner,advisor]) {
    await click(page, 'Close')
    await click(page, 'Inbox')
    assert.equal(await page.getByLabel('Proposal title').count(), 0)
    await click(page, 'New proposal')
    await page.getByLabel('Proposal title').waitFor()
    await click(page, 'Close')
  }
  console.log('SSE: hint append + external lifecycle, annotations, revisions, verdict, proposal and promotion passed')
}
async function ownerFlows(owner, advisor, runs) {
  await click(owner, 'Run controls')
  await owner.getByText('External publication and repository publishing are locked.', { exact: true }).waitFor()
  assert(await button(owner, 'Start').isDisabled())
  assert(await button(owner, 'Stop').isDisabled())
  const stages = picker(owner, 'Stage')
  await stages.click()
  assert.equal(await owner.getByRole('option').count(), 3)
  assert.deepEqual((await owner.getByRole('option').allTextContents()).map(text => text.split(' · ')[0]), ['Evaluate admission','Start proof','Build paper'])
  await owner.getByRole('option').filter({ hasText: 'Start proof' }).click()
  await owner.getByText(/Proof unavailable/).waitFor()
  await capture(owner, 'run-controls')
  await owner.getByLabel('Minutes', { exact: true }).fill('165')
  await click(owner, 'Save next-launch limits')
  for (const page of [owner,advisor]) {
    await page.locator('.metrics').filter({ hasText: 'Next limit: 165 min' }).waitFor()
    assert.match(await page.locator('.metrics').innerText(), /2 min used/)
    assert.doesNotMatch(await page.locator('.metrics').innerText(), /2\s*\/\s*165/)
  }
  assert.match(await owner.locator('#restart-impact').innerText(), /preserved.*child run.*admission/)
  await click(owner, 'Restart')
  await click(owner, 'Confirm restart')
  await owner.getByText(/Open .+ · requires admission/).waitFor()
  const child = JSON.parse(readFileSync(join(runs, `${pilotID}-r1`, '01_intake/problem.json'), 'utf8'))
  assert.equal(child.run_id, `${pilotID}-r1`)
  assert.equal(child.budget_cap.max_wall_minutes, 180)
  await click(owner, 'Close')
  await click(owner, 'Account')
  await click(owner, 'Administration')
  assert.equal(await owner.locator('.audit').count(), 0)
  await click(owner, 'Audit')
  const readIDs = async () => {
    const rows = owner.locator('.audit .entry code')
    await rows.first().waitFor()
    return rows.evaluateAll(entries => entries.map(el => Number(el.textContent.match(/^#(\d+)/)[1])))
  }
  const ids = await readIDs()
  assert(await button(owner, 'Earlier').isDisabled())
  assert(await button(owner, 'Later').isEnabled())
  await click(owner, 'Later')
  const next = await readIDs()
  assert(next[0] > ids.at(-1))
  assert.deepEqual([...ids, ...next], (await api(owner, '/api/audit')).body.slice(0, ids.length + next.length).map(e => e.id))
  await owner.locator('.audit').getByText('Publishing locked').first().waitFor()
  await capture(owner, 'audit-log')
  await click(owner, 'Earlier')
  assert.deepEqual(await readIDs(), ids)
  await click(owner, 'Close')
  await click(owner, 'Account')
  await click(owner, 'Administration')
  await click(owner, 'Users')
  const create = owner.locator('dialog details').filter({ hasText: 'New account' })
  await create.locator('summary').click()
  await pick(owner, 'Role', 'advisor')
  await create.getByLabel('Login').fill('reviewer')
  await create.getByLabel('Password').fill(randomBytes(24).toString('base64url'))
  await click(create, 'Create account')
  await owner.locator('dialog summary').filter({ hasText: 'reviewer · advisor' }).waitFor()
  await create.locator('summary').click()
  const account = owner.locator('dialog details').filter({ hasText: 'test-advisor' })
  await account.locator('summary').click()
  await account.getByLabel('Disable account').check()
  expectFailure(advisor, '/api/auth/me', 401)
  await click(account, 'Update account')
  await button(advisor, 'Sign in').waitFor()
  await click(owner, 'Close')
  await click(owner, 'Account')
  await click(owner, 'Sign out')
  await button(owner, 'Sign in').waitFor()
}
async function quasar(page) {
  await tab(page, 'Verify')
  const statement = page.locator('.claim-map .statement')
  for (const [number, label, count] of [[1,'thm:elementary',4],[3,'thm:increasing',8]]) {
    await pick(page, 'Claim', number === 1 ? 'Elementary factor' : 'Increasing steps')
    await page.getByText(`${number} of 4`).waitFor()
    const provenance = page.locator('.claim-map').getByText('Source & provenance')
    await provenance.click()
    await page.getByText(label, { exact: true }).waitFor()
    await provenance.click()
    await statement.locator('.katex').first().waitFor()
    assert.equal(await statement.locator('.katex').count(), count)
    assert.equal(await statement.locator('.katex-error,.math-fallback').count(), 0)
    const text = await statement.textContent()
    assert.doesNotMatch(text, /\\|UnitPair|Formula unavailable/)
    assert.match(text, number === 1 ? /ρ/ : /μ/)
    await statement.scrollIntoViewIfNeeded()
    await capture(page, `quasar-claim-${number}`)
  }
  const checkWidth = async () => {
    await statement.locator('.katex-display').first().waitFor()
    const math = await statement.evaluate(async box => {
      await document.fonts.ready
      const displays = [...box.querySelectorAll('.katex-display')]
      const parent = box.getBoundingClientRect()
      const fits = [...box.querySelectorAll('.formula')].every(el => {
        const rect = el.getBoundingClientRect()
        return rect.left >= parent.left - 1 && rect.right <= parent.right + 1
      })
      const visible = displays.every(el => {
        const rect = el.getBoundingClientRect(), ink = el.querySelector('.katex-html')
        if (el.scrollWidth > el.clientWidth && getComputedStyle(el).overflowX !== 'auto') return false
        el.scrollLeft = 0
        const start = ink.getBoundingClientRect().left
        el.scrollLeft = el.scrollWidth
        const end = ink.getBoundingClientRect().right
        el.scrollLeft = 0
        return start >= rect.left - 1 && end <= rect.right + 1 && el.scrollHeight <= el.clientHeight + 1
      })
      return { displays: displays.length, fits, visible, overflow: box.scrollWidth - box.clientWidth }
    })
    assert.deepEqual(math, { displays: 2, fits: true, visible: true, overflow: 0 })
  }
  await checkWidth()
  await page.setViewportSize({ width: 390, height: 844 })
  await click(page, 'Open inspector')
  await checkWidth()
  await statement.scrollIntoViewIfNeeded()
  await capture(page, 'quasar-claim-3-mobile')
  await click(page, 'Collapse inspector')
  await page.setViewportSize(viewport)
  await statement.waitFor()
  console.log('Quasar GD: Claims 1/3 · 12 expressions, 2 display equations · 0 raw macros, errors or clipped edges')
}

async function inspectOtherRuns(page) {
  await page.locator('.run-row').filter({ hasText: 'BSU T-3' }).click()
  await page.locator('.source[data-source="Challenge.lean"]').waitFor()
  await page.locator('.event[data-stage="3"] .takeaway').filter({ hasText: 'Falsification receipt missing' }).waitFor()
  await page.locator('.event[data-stage="3"] .event-state').filter({ hasText: 'Incomplete' }).waitFor()
  assert.match(await page.locator('.stage-rail button.partial').getAttribute('title'), /Incomplete/)
  assert.match(await page.locator('.run-status').innerText(), /Falsification receipt missing/)
  assert.doesNotMatch(await page.locator('body').innerText(), /In progress|Running|Computation active|— sorry|Wave —|proof gaps/i)
  await page.getByText('5 stages without evidence').waitFor()
  assert.equal(await page.locator('.event.missing:visible').count(), 0)
  await capture(page, 'falsify-partial')
  await page.locator('.stage-rail nav button').nth(1).click()
  await page.locator('.event.missing[data-stage="2"][open]').waitFor()
  assert.equal(await page.locator('.event.missing:visible').count(), 5)
  await tab(page, 'Paper')
  await page.getByText('No paper or reports yet.').waitFor()
  await tab(page, 'Notes')
  await click(page, 'Verdict')
  await page.getByText('Requires a complete stage 06 or 07.').waitFor()
  assert.equal(await button(page, 'Record verdict').count(), 0)
  await clean(page, 'incomplete run')
  for (const [name, file] of [['BSU T-2','Defense brief · RU'],['Tuza 1981','Proof barrier'],['Quasar GD','Defense brief · RU']]) {
    await page.locator('.run-row').filter({ hasText: name }).click()
    await page.locator('.map .vertex').first().waitFor()
    if (name === 'Tuza 1981') {
      await page.locator('.event[data-stage="4"] .takeaway').filter({ hasText: 'Barrier documented' }).waitFor()
      await page.locator('.run-status').filter({ hasText: 'Proof blocked' }).waitFor()
      await button(page, 'View barrier').waitFor()
      assert.match(await page.locator('.metrics').innerText(), /Wave 3/)
      assert.match(await page.locator('.metrics').innerText(), /57 min used/)
      assert.match(await page.locator('.stage-rail button.barrier').getAttribute('title'), /Barrier/)
      assert.match(await page.locator('.vertex.target title').textContent(), /Barrier/)
      await capture(page, 'proof-barrier')
    }
    if (name === 'Quasar GD') await quasar(page)
    await tab(page, 'Paper')
    await pick(page, 'Document', file)
    await page.locator('.prose').waitFor()
    await clean(page, name)
    if (file === 'Defense brief · RU') {
      assert(await page.locator('.prose .katex').count() > 0)
      assert.equal(await page.locator('.math-fallback').count(), 0, name)
    }
  }
  await page.locator('.run-row').filter({ hasText: 'BSU T-1' }).click()
  await ready(page)
}

// Change only disposable artifacts. The real scanner, not a mocked response,
// must separate bound review reports from approval and source gaps from strings.
async function evidenceChanges(page, runs) {
  const path = join(runs, pilotID, '07_referee/siam_referee_audit.json')
  const report = JSON.parse(readFileSync(path, 'utf8'))
  for (const [verdict, label] of [['REQUEST_CHANGES','Changes requested'], ['REJECT','Rejected']]) {
    writeFileSync(path, JSON.stringify({ ...report, verdict }))
    await page.locator('.event.review[data-stage="7"]').getByText(label, { exact: true }).waitFor()
    const run = (await api(page, base)).body
    assert.equal(run.stages[6], 'complete')
    assert.equal(run.referee_status.approved, false)
    assert.equal(await page.locator('.stage-rail nav button.review').getAttribute('title'), `07 Referee · ${label}`)
    assert.equal(await page.locator('.run-status').innerText(), label)
    assert.equal(await page.locator('.event[data-stage="7"] .status-mark:is(.approved,.complete)').count(), 0)
  }
  const tuza = '2026-12-moonshot-tuza-1981'
  writeFileSync(join(runs, tuza, '04_proof/Solution/Presentation.lean'), [
    'def literal : String := "sorry admit"', 'theorem previewGap : 1 = 1 := by',
    '  /- sorry /- admit -/ -/', '  have h : True := by admit', '  sorry', '',
  ].join('\n'))
  await page.locator('.run-row').filter({ hasText: 'Tuza 1981' }).click()
  await page.locator('.source').waitFor()
  await pick(page, 'Declaration', 'Presentation.lean › previewGap')
  await page.locator('.vertex[aria-label^="previewGap "]').waitFor()
  assert.match(await page.locator('.vertex[aria-label^="previewGap "] title').textContent(), /Contains sorry/)
  await pick(page, 'Source range', 'Full file')
  assert.deepEqual(await page.locator('.line .syn-hole').allTextContents(), ['admit','sorry'])
  assert.match((await page.locator('.line .syn-string').allTextContents()).join(''), /"sorry admit"/)
  assert.match((await page.locator('.line .syn-comment').allTextContents()).join(''), /sorry \/- admit/)
  await pick(page, 'Declaration', 'Presentation.lean › literal')
  assert.match(await page.locator('.vertex[aria-label^="literal "] title').textContent(), /Unverified source/)
  await clean(page, 'real scanner gap flags')
}

async function readonlyControls(env) {
  const browser = await chromium.launch({ headless: true, executablePath: browserPath,
    args: [`--ignore-certificate-errors-spki-list=${env.spki}`] })
  try {
    const owner = await signIn(browser, env, 'owner')
    await evidenceChanges(owner, env.runs)
    await owner.locator('.run-row').filter({ hasText: 'Quasar GD' }).click()
    await owner.locator('.map .vertex').first().waitFor()
    await click(owner, 'Run controls')
    const controls = owner.getByRole('dialog', { name: 'Run controls' })
    await controls.getByText('Quasar GD · No active computation', { exact: true }).waitFor()
    assert.match(await controls.innerText(), /Computation is unavailable here\. You can still inspect evidence\./)
    assert.doesNotMatch(await controls.innerText(), /2026-12-wave3a/)
    assert.equal(await controls.getByRole('combobox').count(), 0)
    await capture(owner, 'readonly-controls')
    await click(controls, 'Close')
    // Mutate only the disposable test tree to expose an invalid stage in the UI.
    appendFileSync(join(env.runs, '2026-12-wave3a-quasar-gd', '06_paper/paper.tex'), '\n% binding mismatch\n')
    await owner.locator('.stage-rail .invalid').first().waitFor()
    await owner.locator('.event[data-stage="6"] .event-state').filter({ hasText: 'Integrity conflict' }).waitFor()
    assert.match(await owner.locator('.run-status').innerText(), /Invalid at Paper/)
    await capture(owner, 'integrity-conflict')
  } finally { await browser.close() }
}

mkdirSync('.audit', { recursive: true })
bundles()
await withPilot(readonlyControls, { readonly: true })
await withPilot(async env => {
  const unauthenticated = await env.http.get('/api/runs')
  assert.equal(unauthenticated.status(), 401)
  assert.equal((await unauthenticated.json()).error, 'unauthenticated')
  const browser = await chromium.launch({ headless: true, executablePath: browserPath,
    args: [`--ignore-certificate-errors-spki-list=${env.spki}`, '--disable-lcd-text', '--font-render-hinting=none'] })
  try {
    console.log(`Chromium ${browser.version()} · embedded HTTPS · unauthenticated /api/runs: expected 401`)
    const owner = await signIn(browser, env, 'owner')
    const index = (await api(owner, `${base}/lean`)).body
    assert.deepEqual([index.nodes.length, index.nodes.flatMap(n => n.deps).length, index.claims.length], [20,54,3])
    assert(index.claims.every(c => c.lean_decl === target))
    await owner.locator('.event[data-stage="5"] .takeaway').filter({ hasText: 'Kernel and comparator passed · No proof gaps' }).waitFor()
    assert.equal(await owner.locator('.event .status-mark.complete').count(), 6)
    assert.equal((await api(owner, base)).body.referee_status.approved, false)
    await owner.locator('.event.review[data-stage="7"]').getByText('Referee recommends submission').waitFor()
    assert.equal(await owner.locator('.stage-rail nav button.review').count(), 1)
    assert.doesNotMatch(await owner.locator('.event[data-stage="7"]').innerText(), /Ready for arXiv|Passed|Approved/i)
    await resizePanes(owner)
    await matrix(owner, 'owner', 'dark', visuals)
    await warm(owner, 'owner')
    await matrix(owner, 'owner', 'light', visuals)
    const advisor = await signIn(browser, env, 'advisor')
    await security(owner, advisor)
    await matrix(advisor, 'advisor', 'dark', visuals)
    await warm(advisor, 'advisor')
    await matrix(advisor, 'advisor', 'light', visuals)
    await inspectOtherRuns(advisor)
    await graph(owner)
    await documents(owner)
    await collaborate(owner, advisor, env.runs)
    await ownerFlows(owner, advisor, env.runs)
    await clean(owner, 'logout')
    await clean(advisor, 'session revoked')
    assert.deepEqual(errors, [])
    assert(negatives.every(e => e.http), 'Missing expected negative HTTP response')
    const expected401 = 1 + negatives.filter(e => e.status === 401).length
    const expected403 = negatives.filter(e => e.status === 403).length
    const report = { chromium: browser.version(), visuals, expected401, expected403, errors }
    writeFileSync('.audit/results.json', JSON.stringify(report, null, 2))
    console.log(`${visuals.length} viewports; ${expected401} expected 401, ${expected403} expected 403; 0 unexpected HTTP/console/page errors, overflows or leaks`)
  } catch (error) {
    if (errors.length) console.error(errors)
    for (const [i, context] of browser.contexts().entries()) {
      await context.pages()[0]?.screenshot({ path: `.audit/failure-${i}.png` }).catch(() => {})
    }
    throw error
  } finally { await browser.close() }
})
