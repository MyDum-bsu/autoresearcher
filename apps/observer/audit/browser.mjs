import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { chromium } from 'playwright'
import { session, shots } from './session.mjs'

const browser = await chromium.launch({ headless: true })
const errors = []
const overflows = []
const pictures = []
const checks = []
const report = { browser: browser.version(), checks, pictures, errors, overflows, maxTerracottaPercent: 0 }

async function audit(mode, run) {
  const s = await session(mode)
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, timezoneId: 'UTC',
    locale: 'en-US', extraHTTPHeaders: s.headers, serviceWorkers: 'block' })
  const page = await context.newPage()
  page.setDefaultTimeout(10000)
  page.on('console', msg => { if (msg.type() === 'error') errors.push(msg.text()) })
  page.on('pageerror', error => errors.push(error.message))
  await context.route('**/*', route => {
    const url = new URL(route.request().url())
    if (url.origin === s.url) return route.continue()
    errors.push('unexpected external request: ' + url.origin)
    return route.abort()
  })
  const shot = async (name, width, height) => {
    if (width) await page.setViewportSize({ width, height })
    await page.evaluate(async () => {
      await document.fonts.ready
      await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))
    })
    const overflow = await page.evaluate(() => {
      const width = document.documentElement.clientWidth
      const items = [...document.querySelectorAll('main, header, .plate, .well, .event-row, .desk-foot, .masthead, .proof-controls, .counts, .inspector, dialog[open]')]
      return items.filter(el => el.getBoundingClientRect().right > width + 1 || el.getBoundingClientRect().left < -1 ||
        el.scrollWidth > el.clientWidth + 1).map(el => [el.className, el.clientWidth, el.scrollWidth])
    })
    if (overflow.length) overflows.push({ name, overflow })
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), page.viewportSize().width)
    const path = join(shots, name + '.png')
    const png = await page.screenshot({ path, animations: 'disabled' })
    // Include antialiasing and the grain overlay. Count the entire neighborhood
    // around terracotta, including related syntax ink and the signal lenses.
    const percent = await page.evaluate(async data => {
      const raw = Uint8Array.from(atob(data), c => c.charCodeAt(0))
      const bitmap = await createImageBitmap(new Blob([raw], {type:'image/png'}))
      const canvas = new OffscreenCanvas(bitmap.width, bitmap.height)
      const ctx = canvas.getContext('2d', { willReadFrequently: true })
      ctx.drawImage(bitmap, 0, 0)
      bitmap.close()
      const pixels = ctx.getImageData(0, 0, canvas.width, canvas.height).data
      let accent = 0
      for (let i=0; i<pixels.length; i+=4) {
        if (Math.abs(pixels[i]-166)<=40 && Math.abs(pixels[i+1]-65)<=40 && Math.abs(pixels[i+2]-43)<=40) accent++
      }
      return 100 * accent / (pixels.length/4)
    }, png.toString('base64'))
    assert(percent <= 5, 'Terracotta coverage exceeded 5% for ' + name)
    report.maxTerracottaPercent = Math.max(report.maxTerracottaPercent, percent)
    pictures.push(path)
  }
  try {
    await page.goto(s.url, { waitUntil: 'domcontentloaded' })
    await page.getByRole('heading', { name: 'Proof telemetry' }).waitFor()
    await page.getByText('Connected', { exact: true }).waitFor()
    assert.equal(await page.locator('.window-actions,.edge').count(), 0)
    await run({ page, s, shot })
    checks.push(mode + ' complete')
  } finally {
    await context.close()
    await s.stop()
  }
}

try {
  await audit('real', async ({ page, s, shot }) => {
    const snap = s.snapshot
    s.verifyLegacyMetrics()
    checks.push('independent SQLite count, comparator, compile failures, weighted Apollo and positive-stage median')
    report.real = { metrics: snap.metrics, archiveCount: snap.archives.length, databases: snap.databases.length, herdr: snap.herdr_ok }
    assert.equal(snap.archives.length, s.entries.length)
    assert(snap.archives.some(a => a.root_id === 'ar') && snap.archives.some(a => a.root_id === 'papers'))
    assert(snap.archives.every(a => a.has_explorer && a.status !== 'hash_mismatch'))
    await page.getByRole('heading', { name: 'theorem v6_pos_target' }).waitFor()
    assert.equal(await page.locator('.counts dd').first().textContent(), String(snap.metrics.kernel_verified_targets))
    assert.equal(await page.locator('.counts dd').last().textContent(), 'unknown / manual')
    assert.equal(await page.locator('.node').count(), 8)
    assert.equal(await page.locator('iframe').count(), 0)
    for (const [w,h] of [[1440,900],[1280,800],[820,700],[390,844]]) await shot('overview-' + w + 'x' + h,w,h)
    const material = await page.evaluate(() => {
      const css = getComputedStyle(document.documentElement)
      const led = document.querySelector('.led').getBoundingClientRect()
      const fonts = new Set([...document.querySelectorAll('main *, header *')].map(element =>
        getComputedStyle(element).fontFamily.split(',')[0].replaceAll('"','')))
      return {
        colors: ['--desk','--well','--plate','--forest','--rust'].map(name=>css.getPropertyValue(name).trim().toUpperCase()),
        led: [led.width, led.height], fonts: [...fonts].sort(),
        grain: getComputedStyle(document.body,'::after').pointerEvents,
      }
    })
    assert.deepEqual(material, {colors:['#EFEAE0','#E4DDD0','#FAF6EE','#1F4E3D','#A6412B'],
      led:[7,7], fonts:['IBM Plex Mono','IBM Plex Sans'], grain:'none'})
    report.material = material
    checks.push('five palette tokens, two font families, 7px LED and non-interactive grain')
    await page.setViewportSize({ width: 1440, height: 900 })
    const gap = page.getByRole('button', { name: 'lemma Solution.Main.convex_sq_gap' })
    await gap.click()
    await page.getByRole('heading', { name: 'lemma convex_sq_gap' }).waitFor()
    await shot('source-selected-1440x900')
    await gap.focus()
    await page.keyboard.press('ArrowRight')
    await page.keyboard.press('Enter')
    await page.getByRole('heading', { name: 'theorem v6_pos_target' }).waitFor()
    await page.getByRole('button', { name: 'Find declarations' }).click()
    await page.getByRole('searchbox', { name: 'Find declaration' }).fill('jensen')
    await page.getByRole('button', { name: 'Solution.Helper.jensen_sq_identity' }).click()
    await page.getByRole('heading', { name: 'lemma jensen_sq_identity' }).waitFor()
    await page.getByRole('button', { name: 'Show graph' }).click()
    checks.push('source links, search and keyboard selection')
    const open = page.getByRole('button', { name: 'Open Explorer' })
    const response = page.waitForResponse(r => r.url().endsWith('/index.html'))
    await open.click()
    const archived = await response
    assert.equal(archived.status(), 200)
    assert.equal(archived.headers()['content-security-policy'], "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; connect-src 'none'; form-action 'none'; frame-ancestors 'self'")
    const frame = page.locator('iframe')
    assert.equal(await frame.getAttribute('sandbox'), 'allow-scripts')
    assert.equal(await frame.getAttribute('referrerpolicy'), 'no-referrer')
    const chip = page.frameLocator('iframe').locator('[data-pick-node="convex_sq_gap"]')
    await chip.click()
    assert((await chip.getAttribute('class')).includes('is-active'))
    assert(await chip.evaluate(() => {
      try { void parent.document.body; return false } catch { return self.origin === 'null' }
    }))
    await shot('sandbox-1440x900')
    await page.getByRole('button', { name: 'Close dialog' }).click()
    checks.push('verified HTML, opaque iframe, script click, parent DOM denied')
    await page.getByRole('button', { name: 'Archive', exact: true }).click()
    await page.getByRole('heading', { name: 'Formal Math Papers' }).waitFor()
    await shot('archive-1280x800', 1280,800)
    await shot('archive-390x844', 390,844)
    await page.setViewportSize({width:1280,height:800})
    for (const a of snap.archives) {
      const graph = await s.read('/api/archives/' + a.opaque_id + '/graph')
      assert.equal(graph.status, 200)
      assert((await graph.json()).length > 0)
    }
    await page.locator('article').filter({hasText:'2026-graph-conjectures-lean4'}).getByRole('button', { name: 'Show graph' }).click()
    await page.locator('.diagram').waitFor()
    await shot('paper-1280x800')
    await page.keyboard.press('Alt+3')
    await page.getByRole('heading', { name: 'Herdr terminals' }).waitFor()
    if (snap.herdr_ok) {
      const here = JSON.parse(execFileSync('hc', ['ls','--json'])).terminals.find(t => t.cwd?.endsWith('/ar-live-observer'))
      if (here && snap.terminals.some(t => t.address === here.address)) {
        await page.locator('.terminal-list button').filter({ hasText: here.address }).click()
        assert.equal(await page.locator('.tail pre').count(), 0)
        await page.getByRole('button', {name:'Read tail'}).click()
        await page.locator('.tail pre').waitFor()
        assert((await page.locator('.tail pre').evaluate(el => new TextEncoder().encode(el.textContent).length)) <= 16384)
        checks.push('real allowlisted Herdr tail on demand, no tail persisted')
      }
    }
    await page.keyboard.press('Alt+1')
    await page.locator('.events').evaluate(el => el.scrollIntoView())
    await shot('events-1280x800')
    await shot('events-820x700', 820,700)
    await page.setViewportSize({width:1280,height:800})
    await page.locator('button.event-row').first().click()
    await page.getByRole('dialog').waitFor()
    await shot('event-detail-1280x800')
    await page.keyboard.press('Escape')
    await page.getByRole('dialog').waitFor({ state: 'detached' })
    await page.getByRole('button', { name: /Connection settings/ }).click()
    await shot('connection-1280x800')
    await page.keyboard.press('Escape')
    await page.getByRole('combobox').selectOption(snap.archives[0].opaque_id)
    await page.getByRole('heading', { name: 'theorem v6_pos_target' }).waitFor()
    s.disconnect()
    await page.getByText('Reconnecting', { exact: true }).waitFor()
    await shot('reconnecting-1280x800')
    await page.getByText('Connected', { exact: true }).waitFor()
    assert(s.resumes.some(id => id.startsWith(snap.server_epoch + ':')))
    s.addEvent()
    await page.getByText('audit_stream_check', {exact:true}).waitFor()
    await page.getByText('1 recent run', { exact: true }).waitFor()
    await page.getByRole('searchbox', {name:'Filter events'}).fill('audit_stream_check')
    assert.equal(await page.locator('button.event-row').count(),1)
    assert((await page.locator('button.event-row').textContent()).includes('Compile error'))
    assert.equal(await page.locator('.counts dd').first().textContent(), String(snap.metrics.kernel_verified_targets))
    await page.locator('.events').evaluate(el => el.scrollIntoView({block:'end'}))
    await shot('live-write-fixture-1280x800')
    checks.push('SSE disconnect, automatic reconnect, committed INSERT and compile_error')
  })
  await audit('mixed', async ({ page, s, shot }) => {
    assert.deepEqual(s.snapshot.databases[0].schemas, ['lemma_events', 'candidate_events'])
    assert.equal(s.snapshot.metrics.novelty_passes, 1)
    const counts = ['1','1','—','—','unknown / manual']
    assert.deepEqual(await page.locator('.counts dd').allTextContents(), counts)
    assert.equal(await page.locator('button.event-row').count(), 4)
    assert((await page.locator('.events footer').textContent()).includes('1 novelty pass overall'))
    await shot('mixed-1280x800', 1280,800)
    await page.locator('button.event-row').filter({ hasText:'candidate_42' }).click()
    await page.getByText('Distinct statement').waitFor()
    await page.getByText('Evidence · review_record_42').waitFor()
    await shot('candidate-gate-820x700', 820,700)
    await page.keyboard.press('Escape')
    await page.locator('button.event-row').filter({ hasText:'bounded_sum' }).first().click()
    await page.getByText('0 / —', {exact:true}).waitFor()
    await page.getByText('18.5 ms', {exact:true}).waitFor()
    await page.keyboard.press('Escape')
    await page.evaluate(() => window.scrollTo(0,0))
    const stale = page.getByText('Stale DB', { exact:true })
    s.acquireLock()
    try {
      await stale.waitFor()
      assert.deepEqual(await page.locator('.counts dd').allTextContents(), counts)
      assert.equal(await page.locator('button.event-row').count(), 4)
      await shot('locked-820x700')
    } finally {
      s.releaseLock()
    }
    await stale.waitFor({ state:'detached' })
    await page.getByText(/No active runs/).waitFor()
    assert.deepEqual(await page.locator('.counts dd').allTextContents(), counts)
    checks.push('mixed adapters, one verified target, one legacy event, novelty evidence, null vs zero, EXCLUSIVE lock stale and recovery')
    // A 204 leaves the browser EventSource CLOSED. There is no implicit
    // reconnect in this case, so a new subscription must get a full snapshot.
    const stopped = page.waitForResponse(r => r.url().endsWith('/api/events') && r.status() === 204)
    await page.route('**/api/events', r => r.fulfill({ status:204 }), { times:1 })
    s.disconnect()
    await stopped
    await page.getByText('Reconnecting', {exact:true}).waitFor()
    await page.getByText('Connected', {exact:true}).waitFor()
    assert(s.connected())
    checks.push('recovered a closed EventSource after a one-shot empty response')
  })
  await audit('idle', async ({page,shot}) => {
    await page.getByText(/No active runs/).waitFor()
    assert.deepEqual(await page.locator('.counts dd').allTextContents(), ['0','0','—','—','unknown / manual'])
    await shot('idle-1280x800',1280,800)
    await page.getByRole('button',{name:'Terminals',exact:true}).click()
    await page.getByText('Herdr unavailable. Terminal reads are paused.').waitFor()
    await shot('herdr-unavailable-820x700',820,700)
  })
  await audit('stale', async ({page,shot}) => {
    await page.getByText('Stale DB', { exact: true }).waitFor()
    assert.deepEqual(await page.locator('.counts dd').allTextContents(), ['—','—','—','—','unknown / manual'])
    await shot('stale-820x700',820,700)
  })
  await audit('changed', async ({page, s, shot}) => {
    assert.equal(s.snapshot.archives[0].status, 'hash_mismatch')
    await page.getByText(/Source unavailable/).waitFor()
    assert.equal(await page.getByRole('button', { name: 'Open Explorer' }).count(),0)
    assert.equal(s.graphRequests(),0)
    await shot('integrity-error-820x700',820,700)
    checks.push('rejected modified Lean package, no graph or HTML served')
  })
  assert.deepEqual(errors, [])
  assert.deepEqual(overflows, [])
  console.log(JSON.stringify(report, null, 2))
} finally {
  writeFileSync(join(shots,'audit.json'), JSON.stringify(report,null,2) + '\n')
  await browser.close()
}
