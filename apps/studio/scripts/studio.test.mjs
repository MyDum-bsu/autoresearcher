import assert from 'node:assert/strict'
import { readFileSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import test from 'node:test'
import { APCAcontrast, sRGBtoY } from 'apca-w3'
import katex from 'katex'
import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { RequestError } from '../src/api.ts'
import { layout } from '../src/graph.ts'
import { code, excerpt, isStale, related, sourcePath, stageNumber } from '../src/model.ts'
import { display, inlineParts, mathOptions, proxyBase, serverOrigin } from '../src/safety.ts'
import { accents, contrasts, defaults, planes, presets, tokens } from '../src/theme.ts'
import { hash, leak, pdfHash, pilotID, target, withPilot } from './pilot.mjs'

const rgb = hex => hex.slice(1).match(/../g).map(s => parseInt(s, 16))
const limits = { ink: 90, muted: 60, soft: 38 }

test('exact default token contract and APCA on every plane in all 300 preference combinations', () => {
  assert.deepEqual(Object.values(tokens(defaults)), [
    '#09090B','#0B0B0D','#0E0E10','#141416','#18181A','#1E1E20','#1B1B1D','#222224','#2E2E30','#ECECE8','#B5B5B8','#8B8B90','#6EC89F',
  ])
  assert.deepEqual(Object.keys(presets), ['orca-obsidian','graphite','warm-paper','high-contrast'])
  let count = 0
  for (const preset of Object.keys(presets)) for (const accent of accents) for (const contrast of contrasts) {
    for (let surface_tone = -2; surface_tone <= 2; surface_tone++) {
      const palette = tokens({ preset, accent, contrast, surface_tone })
      count++
      if (preset === 'orca-obsidian') for (const key of [...planes, 'line', 'rule']) {
        const [r,,b] = rgb(palette[key])
        assert(Math.abs(r - b) <= 3, `${key}: blue cast`)
      }
      for (const bg of planes) for (const [fg, minimum] of Object.entries(limits)) {
        const lc = Math.abs(APCAcontrast(sRGBtoY(rgb(palette[fg])), sRGBtoY(rgb(palette[bg]))))
        assert(lc >= minimum, `${preset}, tone ${surface_tone}: ${fg} on ${bg} Lc ${lc}`)
      }
    }
  }
  assert.equal(count, 300)
})

test('text and untrusted math cannot mount HTML, images, or active links', () => {
  const input = '<img src=x onerror="alert(1)"> **$x^2$** `a` <script>test()</script>'
  const parts = inlineParts(display(input))
  assert.equal(parts.join(''), input)
  assert.deepEqual(parts.filter((_, i) => i % 2), ['**$x^2$**','`a`'])
  const markup = renderToStaticMarkup(createElement('p', null, ...parts))
  assert.doesNotMatch(markup, /<(?:img|script)\b/i)
  assert.match(markup, /&lt;script&gt;/)
  assert.equal(mathOptions.trust, false)
  for (const tex of ['\\href{javascript:alert(1)}{x}', '\\includegraphics{https://invalid.example/p}', '\\htmlClass{malicious}{x}']) {
    const rendered = katex.renderToString(tex, mathOptions)
    assert.doesNotMatch(rendered, /<(?:img|a|script)\b|class="malicious"/i)
  }
  assert.doesNotMatch(display('Herdr BB SSH cloud-hub cloud-worker hc-space /home/example/data'), leak)
  assert.equal(display('Lemma: a ∈ B, x ∈ \\mathbb{R}'), 'Lemma: a ∈ B, x ∈ \\mathbb{R}')
})

test('sign-in failures distinguish invalid credentials from retryable limits without reflecting raw errors', () => {
  assert.match(new RequestError(401, 'invalid_credentials').message, /Incorrect login or password/)
  assert.match(new RequestError(429, 'login_rate_limited', '287').message, /Too many.+287 s/)
  assert.match(new RequestError(503, 'auth_busy', '2').message, /busy.+2 s/)
  assert.doesNotMatch(new RequestError(500, 'private detail', 'not a duration').message, /private|duration/)
})

test('desktop connections accept only a server origin and an isolated loopback capability', () => {
  assert.equal(serverOrigin('https://studio.example.org:444/'), 'https://studio.example.org:444')
  assert.equal(serverOrigin('http://127.0.0.1:1234'), 'http://127.0.0.1:1234')
  for (const raw of ['https://user@host','https://host/path','http://remote:8080','file:///tmp','https://example.org/?query']) {
    assert.throws(() => serverOrigin(raw))
  }
  const base = 'http://127.0.0.1:51234/p/' + 'a'.repeat(64)
  assert.equal(proxyBase({ base_url: base + '/' }), base)
  for (const raw of [base.slice(0,-1), base.replace('127.0.0.1','example.com'), base + '/api', base + '?q']) {
    assert.throws(() => proxyBase(raw))
  }
})

test('revision checks are path-specific, not just membership in a set of hashes', () => {
  const run = { files: { '06_paper/paper.tex': 'new', other: 'old' }, fingerprints: {}, integrity_issues: [] }
  const anchor = '06_paper/paper.tex#thm:values'
  assert(isStale(run, { anchor, revision_sha256: 'old' }))
  assert(!isStale(run, { anchor, revision_sha256: 'new' }))
  run.integrity_issues.push('06_paper/paper.tex')
  assert(isStale(run, { anchor, revision_sha256: 'new' }))
})

function checkGraph(run, lean) {
  const seen = new Set()
  for (const [file, source] of Object.entries(lean.sources)) assert.equal(hash(source), run.files[sourcePath(file)])
  for (const n of lean.nodes) {
    assert(!seen.has(n.id))
    const lines = excerpt(lean.sources[n.file], n).split('\n')
    assert(lines[0].includes(`${n.kind} ${n.name}`), n.id)
    assert(lines.at(-1).trim())
    for (const dep of n.deps) assert(seen.has(dep), `${dep} → ${n.id}`)
    seen.add(n.id)
  }
  for (const c of lean.claims) {
    assert(seen.has(c.lean_decl))
    assert.equal(c.audit_receipt_sha256, run.files['05_verify/audit-receipt.json'])
  }
}
function checkFirst(run, lean) {
  const nodes = lean.nodes
  assert.deepEqual(run.stages, Array(7).fill('complete'))
  assert.equal(run.audit.sorry_count, 0)
  assert.deepEqual([run.waves_used, run.guard_waves_completed, run.waves_display], [0,0,1])
  assert.equal(run.score.sum, 32)
  assert.equal(run.falsify.checked_points, 35)
  assert.equal(run.tables.tables.flatMap(t => t.cells).length, 149)
  assert.equal(run.tables.scalars.length, 9)
  assert.equal(run.files['06_paper/paper.pdf'], pdfHash)
  assert.equal(nodes.length, 20)
  assert.equal(nodes.filter(n => n.file === 'Solution/Main.lean').length, 11)
  assert.equal(nodes.flatMap(n => n.deps).length, 54)
  const exact = nodes.find(n => n.name === 'exactIff')
  assert.deepEqual([exact.start, exact.end], [150,159])
  assert.deepEqual(exact.deps, ['Challenge.vADR','Challenge.vNoisyOpt','Solution.strictGap','Solution.noiseFloor'])
  const goal = nodes.find(n => n.id === target)
  assert.deepEqual([goal.start, goal.end], [169,209])
  assert(goal.deps.includes(run.problem.challenge_decl))
  assert.deepEqual(run.claims.map(c => [c.tex_label,c.start,c.end]), [
    ['thm:values',135,151],['thm:transition',219,231],['thm:chambers',435,449],
  ])
  assert(run.claims.every(c => c.lean_decl === target))
  for (const n of nodes) assert.equal(related(nodes, run.claims, n.id).length, 3)
  assert.equal(related(nodes, run.claims, exact.id)[0].tex_label, 'thm:transition')
  const all = layout(nodes, goal, exact, 'All', false)
  assert.equal(all.vertices.length, 20)
  assert.equal(all.edges.length, 54)
  for (const narrow of [true,false]) for (const scope of ['Neighbors','Overview']) {
    const graph = layout(nodes, goal, exact, scope, narrow)
    assert(graph.vertices.some(v => v.node === exact))
    assert(graph.edges.every(e => e.to.node.deps.includes(e.from.node.id)))
    assert(graph.vertices.every(v => v.x >= v.width / 2 && v.x + v.width / 2 <= graph.width))
  }
}

test('live scanner: all pilot bindings, BSU T-1 20/54/3, Wave 1 and physical line oracles', () => withPilot(async ({ http, accounts, runs }) => {
  const login = await http.post('/api/auth/login', { data: accounts.owner })
  assert.equal(login.status(), 200)
  async function get(path) {
    const response = await http.get(`/api/runs${path}`)
    assert.equal(response.status(), 200)
    return response.json()
  }
  const list = (await get('')).runs
  assert.deepEqual(list.map(code), ['BSU T-1','BSU T-2','BSU T-3','Tuza 1981','Quasar GD'])
  assert.deepEqual(list.slice(0,4).map(stageNumber), [7,7,3,4])
  for (const item of list) {
    const run = await get(`/${item.id}`)
    const index = await get(`/${item.id}/lean`)
    const history = await get(`/${item.id}/worklog`)
    assert(!leak.test(JSON.stringify([run,index,history])))
    assert(run.integrity_ok)
    assert.equal(run.stages[1] === 'complete', run.novelty?.verdict === 'NO_PRIOR_ART_FOUND')
    assert.equal(run.stages[2] === 'complete', Boolean(run.score?.verdict.startsWith('ADMIT') && run.falsify?.survived))
    assert.equal(run.stages[4] === 'complete', run.audit?.status === 'verified' && run.audit.comparator_pass && run.audit.leanchecker_pass && run.audit.sorry_count === 0)
    if (run.stages[3] === 'barrier') assert(run.files['04_proof/BARRIER_REPORT.md'] && !run.audit)
    if (run.stages[6] === 'complete') assert(run.formalist && run.referee)
    if (run.stages[5] === 'complete') {
      assert(run.build && run.tables && run.claims.length)
      const pdf = await http.get(`/api/runs/${item.id}/pdf`)
      assert.equal(hash(await pdf.body()), run.files['06_paper/paper.pdf'])
      const tex = await (await http.get(`/api/runs/${item.id}/documents/paper.tex`)).text()
      for (const c of run.claims) assert(excerpt(tex, c).includes(`\\label{${c.tex_label}}`))
    }
    checkGraph(run, index)
    if (run.id === pilotID) checkFirst(run, index)
  }
  // A changed binding on the disposable copy must not appear as a valid link.
  const path = join(runs, pilotID, '06_paper/claim_map.json')
  const claims = JSON.parse(readFileSync(path, 'utf8'))
  for (const change of [{ audit_receipt_sha256: 'stale' }, { lean_decl: 'Solution.fake' }, { tex_label: 'missing' }]) {
    writeFileSync(path, JSON.stringify({ ...claims, claims: [{ ...claims.claims[0], ...change }] }))
    const invalid = await get(`/${pilotID}`)
    assert.equal(invalid.stages[5], 'invalid')
    assert.equal(invalid.claims.length, 0)
  }
}))
