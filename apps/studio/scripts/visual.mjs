import assert from 'node:assert/strict'
import { readFileSync, readdirSync } from 'node:fs'
import { APCAcontrast, sRGBtoY } from 'apca-w3'
import { leak } from './pilot.mjs'

const planes = ['well','rail','canvas','panel','surface','lift','hover']
const minimum = { ink: 90, muted: 60, soft: 38, accent: 60 }
const rgb = hex => hex.slice(1).match(/../g).map(s => parseInt(s, 16))
export const button = (page, name) => page.getByRole('button', { name, exact: true })
export const click = (page, name) => button(page, name).click()
export const tab = (page, name) => click(page.locator('.inspector-tabs'), name)
export function bundles() {
  const files = readdirSync('dist', { recursive: true }).filter(name => /\.(html|js|css|svg|md)$/.test(name))
  assert(files.includes('index.html') && files.some(name => name.endsWith('.js')))
  for (const name of files) {
    const body = readFileSync(`dist/${name}`, 'utf8')
    assert(!leak.test(body), `Runtime reference in ${name}`)
    assert(!/localStorage|TactileJig|studio-prototype|pilot\.json/.test(body), `Rehearsal code in ${name}`)
  }
}

export async function clean(page, label) {
  const issues = await page.evaluate(async pattern => {
    await document.fonts.ready
    await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))
    const errors = []
    if (new RegExp(pattern, 'i').test(document.documentElement.outerHTML)) errors.push('runtime leak')
    if (window.xssProbe || document.querySelector('img[onerror],script:not([src])')) errors.push('HTML injection')
    if (document.querySelector('.katex-error')) errors.push('KaTeX error')
    if (document.querySelector('select')) errors.push('native dropdown')
    if (document.querySelector('.window-controls, [data-tauri-drag-region]')) errors.push('desktop chrome in browser')
    if (document.querySelector('.mast [aria-label="Appearance"]')) errors.push('permanent appearance control')
    const ids = Array.from(document.querySelectorAll('[id]'), el => el.id)
    if (new Set(ids).size !== ids.length) errors.push('duplicate id')
    for (const el of document.querySelectorAll('html,body,.studio,.mast,.stage-rail,.stage-rail nav,.workspace,.map-foot,.sidebar,.desk,.inspector,.inspector-tabs,.lean,.source,.journal,.events,.notes,.verification,.reader,.paper-scroll,.dialog-body,dialog[open]')) {
      if (el.clientWidth && el.scrollWidth > el.clientWidth + 1) errors.push(`${el.className || el.tagName} overflow: ${el.scrollWidth - el.clientWidth}`)
    }
    return errors
  }, leak.source)
  assert.deepEqual(issues, [], label)
}

function contrast(tokens, preset) {
  for (const key of [...planes, 'rule','line', ...Object.keys(minimum)]) {
    assert.match(tokens[key], /^#[a-f\d]{6}$/i)
    if (preset === 'dark' && !['ink','muted','soft','accent'].includes(key)) {
      const [r,,b] = rgb(tokens[key])
      assert(Math.abs(b - r) <= 3, `Blue cast on ${key}`)
    }
  }
  const scores = {}
  for (const [fg, limit] of Object.entries(minimum)) {
    const lc = Math.min(...planes.map(bg => Math.abs(APCAcontrast(sRGBtoY(rgb(tokens[fg])), sRGBtoY(rgb(tokens[bg]))))))
    assert(lc >= limit, `${fg} Lc ${lc} < ${limit}`)
    scores[fg] = Number(lc.toFixed(2))
  }
  return scores
}
async function pixels(page, bytes) {
  return page.evaluate(async encoded => {
    const img = new Image()
    img.src = `data:image/png;base64,${encoded}`
    await img.decode()
    const ctx = new OffscreenCanvas(img.width, img.height).getContext('2d')
    ctx.drawImage(img, 0, 0)
    const data = ctx.getImageData(0, 0, img.width, img.height).data
    let n = 0
    for (let i = 0; i < data.length; i += 4) {
      const r = data[i], g = data[i + 1], b = data[i + 2]
      if (Math.max(r,g,b) - Math.min(r,g,b) > 35) n++
    }
    return n * 400 / data.length
  }, bytes.toString('base64'))
}
async function sidebar(page) {
  const rows = await page.locator('.run-row').evaluateAll(items => items.map(el => {
    const s = getComputedStyle(el)
    const dot = el.querySelector('.dot')?.getBoundingClientRect()
    const fraction = el.querySelector('.fraction')
    return {
      flat: ['borderLeftWidth','borderRightWidth','borderTopWidth','borderBottomWidth','borderRadius'].every(k => s[k] === '0px') && s.boxShadow === 'none',
      dots: el.querySelectorAll('.dot').length, size: [dot?.width, dot?.height], fraction: fraction?.textContent,
      font: getComputedStyle(fraction).fontFamily, align: getComputedStyle(fraction).textAlign,
      extra: el.querySelectorAll('svg,.segment,.run-progress,progress').length, children: el.children.length,
    }
  }))
  assert.equal(rows.length, 5)
  for (const r of rows) {
    assert(r.flat && r.dots === 1 && r.extra === 0 && r.children === 3, 'Expected a flat dot, title and fraction only')
    assert.deepEqual(r.size, [6,6])
    assert.match(r.fraction, /^0[0-7]\/07$/)
    assert.match(r.font, /mono/i)
    assert.equal(r.align, 'right')
  }
  for (const stage of ['07/07','04/07','03/07']) assert(rows.some(r => r.fraction === stage))
}
async function inspector(page) {
  const tabs = page.locator('.inspector-tabs button')
  assert.deepEqual(await tabs.allTextContents(), ['Lean','Verify','Paper','Notes'])
  assert.equal(await tabs.locator('*').count(), 0)
  const active = page.locator('.inspector-tabs [aria-pressed=true]')
  assert.equal(await active.evaluate(el => getComputedStyle(el).borderBottomWidth), '1px')
  assert.equal(await active.evaluate(el => getComputedStyle(el).borderBottomStyle), 'solid')
}
export async function capture(page, label) {
  await clean(page, label)
  const bytes = await page.screenshot({ path: `.audit/${label}.png`, animations: 'disabled' })
  const accent = await pixels(page, bytes)
  assert(accent <= 5, `${label}: accent coverage ${accent}`)
  return Number(accent.toFixed(3))
}
export async function matrix(page, role, preset, report) {
  for (const [width,height] of [[1440,900],[1280,800],[390,844]]) {
    const label = `${role}-${preset}-${width}x${height}`
    await page.setViewportSize({ width, height })
    await page.locator('.vertex').first().waitFor()
    const accent = await capture(page, label)
    const result = await page.evaluate(keys => {
      const root = document.documentElement
      const style = getComputedStyle(root)
      const measure = sel => document.querySelector(sel)?.getBoundingClientRect()
      return {
        preset: root.dataset.preset, tokens: Object.fromEntries(keys.map(k => [k,style.getPropertyValue(`--${k}`).trim()])),
        title: document.querySelector('.run-name').innerText, metrics: document.querySelector('.metrics').innerText,
        header: measure('.mast').height, left: measure('.sidebar')?.width, right: measure('.inspector')?.width,
        stagePositions: [...document.querySelectorAll('.stage-rail nav button')].map(el => el.getBoundingClientRect().top),
      }
    }, [...planes,'line','rule','ink','muted','soft','accent'])
    assert.equal(result.preset, preset)
    assert.match(result.title, /BSU T-1/)
    assert.match(result.metrics, /Wave 1\b/)
    assert.match(result.metrics, /Verified · 7\/7/)
    assert.equal(result.tokens.accent, preset === 'dark' ? '#D4D4CE' : '#2E2D2A')
    assert.deepEqual(planes.slice(0, 4).map(key => result.tokens[key]), preset === 'dark'
      ? ['#050506', '#070708', '#0A0A0B', '#0F0F11'] : ['#EEECE7', '#F3F1EC', '#F6F4EF', '#FAF9F5'])
    assert.doesNotMatch(result.metrics, /0 waves|Wave 0/)
    assert.equal(result.header, 48)
    assert.equal(result.stagePositions.length, 7)
    assert.equal(new Set(result.stagePositions).size, 1)
    const lc = contrast(result.tokens, preset)
    if (width === 390) {
      await click(page, 'Open sidebar')
      await sidebar(page)
      await clean(page, `${label}-sidebar`)
      await click(page, 'Collapse sidebar')
      await click(page, 'Open inspector')
      await inspector(page)
      await clean(page, `${label}-inspector`)
      await click(page, 'Collapse inspector')
    } else {
      assert.deepEqual([result.left,result.right], [240,380])
      await sidebar(page)
      await inspector(page)
    }
    report.push({ label, accent, lc })
    console.log(`${label}: accent ${accent}%, APCA ${lc.ink}/${lc.muted}/${lc.soft} · accent Lc ${lc.accent}`)
  }
  await page.setViewportSize({ width: 1440, height: 900 })
}
