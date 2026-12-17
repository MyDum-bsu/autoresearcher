// Run under a private xvfb-run display. For Wayland, the X11 display is
// only the virtual monitor and pointer for a nested Weston compositor.
import assert from 'node:assert/strict'
import { execFileSync, spawn } from 'node:child_process'
import { once } from 'node:events'
import { copyFileSync, existsSync, mkdirSync, writeFileSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'
import { session, shots } from './session.mjs'

const mode = process.argv[2]
assert(['x11','wayland'].includes(mode))
const wayland = mode === 'wayland'
const scale = Number(process.env.AUDIT_SCALE || 1)
assert([1,2].includes(scale))
const binary = resolve(process.argv[3] ?? 'src-tauri/target/release/ar-observer')
const distribution = binary.endsWith('.AppImage') ? 'appimage-' : binary.includes('/deb-unpacked/') ? 'deb-' : ''
const tag = distribution + mode + '-' + scale + 'x'
const probe = process.argv[3] === 'probe'
const prefix = process.env.LOCAL ?? '/usr'
const monitor = { w: (wayland ? 1680 : 1920) * scale, h: (wayland ? 1080 : 1250) * scale }
const children = []
const report = { backend: mode, scale, binary, checks: [] }
const s = await session(probe ? 'idle' : 'real')
const env = { ...process.env, GDK_BACKEND: mode, WEBKIT_DISABLE_DMABUF_RENDERER: '1', XDG_RUNTIME_DIR: s.dir }
if (wayland) {
  env.WAYLAND_DISPLAY = 'ar-test'
} else {
  env.GDK_SCALE = String(scale)
  delete env.WAYLAND_DISPLAY
}

function launch(file, args, options) {
  const proc = spawn(file, args, { stdio: ['ignore', 'inherit', 'inherit'], ...options })
  children.push(proc)
  return proc
}
function xdo(...args) {
  return execFileSync('xdotool', args.map(v => String(v)), {stdio:['ignore','pipe','ignore']}).toString().trim()
}
const check = (label, actual) => {
  report.checks.push({label, actual})
  console.log('PASS', tag, label, actual)
}
async function startDesktop() {
  if (wayland) {
    const config = join(s.dir,'weston.ini')
    writeFileSync(config, [
      '[shell]', 'client=' + prefix + '/libexec/weston-desktop-shell',
      'locking=false', 'panel-position=none', 'background-color=0xff364752', 'background-image=',
      'animation=none', 'startup-animation=none', 'close-animation=none', '',
    ].join('\n'))
    const wm = launch('weston', ['-B','x11','--renderer=pixman','--width=1680','--height=1080',
      '--scale=' + scale, '--shell=desktop-shell.so','--idle-time=0','-S',env.WAYLAND_DISPLAY,
      '--config=' + config, '--log=' + join(s.dir, 'weston.log')], { env: { ...process.env, XDG_RUNTIME_DIR: s.dir } })
    for (let i = 0; i < 60 && !existsSync(join(s.dir, env.WAYLAND_DISPLAY)) && wm.exitCode === null; i++) await delay(100)
    assert.equal(wm.exitCode, null, 'Weston startup failed')
  } else {
    launch('openbox', ['--config-file', resolve(prefix,'../etc/xdg/openbox/rc.xml')], { env: { ...env, HOME: s.dir } })
  }
  await delay(800)
  xdo('mousemove', monitor.w / 2, monitor.h / 2)
}

function grab(file, area) {
  const {x, y, w, h} = area ?? { x:0, y:0, ...monitor }
  const args = ['-hide_banner','-loglevel','error','-f','x11grab','-draw_mouse','0','-video_size', w+'x'+h,
    '-i', process.env.DISPLAY+'+'+x+','+y, '-frames:v','1','-threads','1']
  return execFileSync('ffmpeg', args.concat(file ? ['-y',file] : ['-pix_fmt','bgr0','-f','rawvideo','pipe:1']),
    {maxBuffer: 4*w*h + 1024})
}

function geometry(title = 'Autoresearcher.*Live Proof Observer') {
  if (!wayland) {
    let id
    try { id = xdo('search','--onlyvisible','--name',title).split('\n')[0] }
    catch { return null }
    const lines = xdo('getwindowgeometry','--shell',id).split('\n')
    const values = Object.fromEntries(lines.map(line => line.split('=')))
    return { x: +values.X, y: +values.Y, w: +values.WIDTH, h: +values.HEIGHT }
  }
  // Wayland deliberately hides client geometry. Measure the opaque cream
  // window against a solid slate monitor, with no inspector or process hooks.
  const {w,h} = monitor
  const buf = grab()
  let x = w, y = h, right = -1, bottom = -1
  const counts = new Uint16Array(w)
  for (let j = 0; j < h; j++) {
    let pixels = 0
    for (let i = 0; i < w; i++) {
      const n = 4*(j*w+i)
      if (buf[n+2] > 212 && buf[n+1] > 198 && buf[n] > 178 && buf[n+2] - buf[n] >= 7) {
        counts[i]++
        pixels++
      }
    }
    if (pixels > 100) {
      y = Math.min(y, j)
      bottom = j
    }
  }
  for (let i = 0; i < w; i++) if (counts[i] > 100) {
    x = Math.min(x, i)
    right = i
  }
  return right < 0 ? null : { x, y, w: right-x+1, h: bottom-y+1 }
}
async function move(x, y, dx, dy) {
  xdo('mousemove', x, y)
  await delay(110)
  xdo('mousedown', 1)
  await delay(180)
  xdo('mousemove', x + Math.sign(dx)*scale, y + Math.sign(dy)*scale)
  await delay(260*scale)
  for (let i = 1; i <= 4; i++) {
    xdo('mousemove', Math.round(x + dx*i/4), Math.round(y + dy*i/4))
    await delay(80)
  }
  xdo('mousemove', x+dx-Math.sign(dx)*scale, y+dy-Math.sign(dy)*scale)
  await delay(100)
  xdo('mousemove', x+dx, y+dy)
  // Allow the compositor's final resize configure to reach GTK before
  // releasing the pointer, including when WebKit is painting at 2x.
  await delay(300)
  xdo('mouseup',1)
  await delay(650*scale)
}
async function click(box, offset, double = false) {
  xdo('mousemove', box.x + (offset >= 0 ? 0 : box.w) + offset * scale, box.y + 31 * scale)
  await delay(100)
  xdo('click','--repeat',double ? 2 : 1,'--delay','95',1)
  await delay(750*scale)
}
function closeEnough(actual, expected, reason) {
  // Weston can coalesce the last pointer motion on a software display.
  // Verify every axis within one step of a four-step 16/20 px drag.
  assert(Math.abs(actual-expected) <= (wayland ? 5 : 3)*scale, reason + ' expected ' + expected + ', got ' + actual)
}
// At 2x resolution, software compositing can complete well after the
// input dispatch. Wait for actual geometry without repeating the gesture.
async function waitForWindow(test, title) {
  const deadline = Date.now() + 10000
  do {
    const box = geometry(title)
    if (test(box)) return box
    await delay(180)
  } while (Date.now() < deadline)
  assert.fail('window did not reach the expected geometry')
}
async function exercise() {
  const config = join(s.dir,'.config/autoresearcher')
  mkdirSync(config, { recursive: true, mode: 0o700 })
  copyFileSync(s.credential,join(config,'observer.token'))
  writeFileSync(join(config,'observer.url'),s.url+'\n',{mode:0o600})
  const appEnv = { ...env, HOME:s.dir, XDG_CONFIG_HOME:join(s.dir,'.config'),
    XDG_CACHE_HOME:join(s.dir,'.cache'), XDG_DATA_HOME:join(s.dir,'.local/share'), APPIMAGE_EXTRACT_AND_RUN:'1' }
  // The tested desktop must not depend on any non-system WM libraries.
  delete appEnv.LD_LIBRARY_PATH
  delete appEnv.WESTON_MODULE_MAP
  const proc = launch(binary, [], { env:appEnv })
  for (let i=0; i<240 && !s.graphRequests() && proc.exitCode == null && !proc.signalCode; i++) await delay(200)
  assert(s.graphRequests() > 0, 'desktop did not load a graph from the authenticated daemon')
  await delay(1600)
  let box = geometry()
  assert(box, 'no visible Observer')
  console.log('Initial window', box)
  closeEnough(box.w, 1280*scale,'window width')
  // GTK on Wayland can add its original header allocation to the usable
  // page. Require a frameless surface and check all deltas against this size.
  assert(box.h >= 800*scale && box.h <= 846*scale,'initial height')
  const file = join(shots,'native-' + tag + '.png')
  grab(file,box)
  check('real graph and startup geometry', box)
  report.screenshot = file
  const dx = Math.round((monitor.w - box.w)/2) - box.x + 32*scale
  const dy = Math.round((monitor.h - box.h)/2) - box.y + 20*scale
  await move(box.x+172*scale,box.y+31*scale,dx,dy)
  const dragged = await waitForWindow(b => b && b.x !== box.x && b.y !== box.y)
  closeEnough(dragged.x,box.x+dx,'drag x')
  closeEnough(dragged.y,box.y+dy,'drag y')
  check('drag',dragged)
  box = dragged
  for (const [offset, double] of [[170,true],[-74,false]]) {
    await click(box, offset, double)
    const full = await waitForWindow(b => b && b.w === monitor.w && b.h === monitor.h)
    closeEnough(full.w, monitor.w,'maximize width')
    closeEnough(full.h, monitor.h,'maximize height')
    await click(full, offset, double)
    const restored = await waitForWindow(b => b && b.w === box.w && b.h === box.h)
    closeEnough(restored.w, box.w,'restore width')
    closeEnough(restored.h, box.h,'restore height')
    check((double ? 'double click' : 'vector button') + ' maximize and restore', { full, restored })
    box = restored
  }
  if (!wayland) {
    // Open the actual dedicated viewer in the distributed binary. Its
    // trusted GTK title bar is outside the document, with zero WebView ACLs.
    xdo('mousemove',box.x+box.w-138*scale,box.y+265*scale)
    xdo('click',1)
    let viewer
    for (let i=0; i<100 && !viewer; i++) {
      await delay(150)
      viewer = geometry('^Proof Explorer$')
    }
    assert(viewer,'viewer did not open')
    let painted = false
    for (let i = 0; i < 24 && !painted; i++) {
      await delay(600)
      const pixels = grab(null, { ...viewer, y: viewer.y+60*scale, h:viewer.h-60*scale })
      let ink = 0
      for (let j=0; j < pixels.length; j+=4) if (pixels[j+2] < 120 && pixels[j+1] < 120) ink++
      painted = ink > 3000*scale*scale
    }
    assert(painted, 'archived proof did not paint beneath the native bar')
    await delay(350)
    report.viewer = join(shots,'viewer-'+tag+'.png')
    grab(report.viewer, viewer)
    // Exercise the native GTK title strip too. Its gestures are deliberately
    // outside the untrusted page and cannot depend on any Tauri IPC.
    const title = '^Proof Explorer$'
    const original = viewer
    await move(viewer.x+130*scale, viewer.y+21*scale, 48*scale, 36*scale)
    viewer = await waitForWindow(b => b && b.x !== original.x && b.y !== original.y, title)
    closeEnough(viewer.x, original.x+48*scale, 'viewer drag x')
    closeEnough(viewer.y, original.y+36*scale, 'viewer drag y')
    check('GTK viewer drag',viewer)
    for (const [offset, double] of [[150,true],[-60,false]]) {
      await click(viewer, offset, double)
      const full = await waitForWindow(b => b && b.w === monitor.w && b.h === monitor.h, title)
      await click(full, offset, double)
      viewer = await waitForWindow(b => b && b.w === original.w && b.h === original.h, title)
      check('GTK viewer ' + (double ? 'double click' : 'vector button') + ' maximize and restore',viewer)
    }
    xdo('mousemove',viewer.x+viewer.w-20*scale,viewer.y+21*scale)
    xdo('click',1)
    await delay(850)
    assert.equal(geometry('^Proof Explorer$'),null,'native viewer close')
    check('separate viewer and GTK close',viewer)
  }
  for (const edge of ['N','NE','E','SE','S','SW','W','NW']) {
    const sx = edge.includes('W') ? 1 : edge.includes('E') ? -1 : 0
    const sy = edge.includes('N') ? 1 : edge.includes('S') ? -1 : 0
    const x = box.x + (sx > 0 ? 3*scale : sx < 0 ? box.w-3*scale : Math.floor(box.w/2))
    const y = box.y + (sy > 0 ? 3*scale : sy < 0 ? box.h-3*scale : Math.floor(box.h/2))
    await move(x, y, sx*20*scale, sy*16*scale)
    const next = await waitForWindow(b => b && (!sx || b.w < box.w) && (!sy || b.h < box.h))
    closeEnough(next.w, box.w-Math.abs(sx)*20*scale, edge+' width')
    closeEnough(next.h, box.h-Math.abs(sy)*16*scale, edge+' height')
    closeEnough(next.x, box.x+Math.max(0,sx)*20*scale, edge+' x')
    closeEnough(next.y, box.y+Math.max(0,sy)*16*scale, edge+' y')
    check('resize ' + edge, next)
    box = next
  }
  if (!wayland) {
    const id = xdo('search','--onlyvisible','--name','Autoresearcher.*Live Proof Observer').split('\n')[0]
    await click(box,-110)
    await waitForWindow(b => b === null)
    xdo('windowactivate',id)
    await delay(700)
    box = await waitForWindow(b => b !== null)
    check('minimize and restore',box)
  }
  if (!binary.endsWith('.AppImage')) {
    // Suspend only the test process. Interrupt HTTP and commit an event to
    // the isolated database while it is stopped. No host power state changes.
    assert(s.connected())
    const requests = s.snapshotRequests()
    const resumed = s.resumes.length
    assert(proc.kill('SIGSTOP'))
    try {
      s.disconnect()
      s.addEvent()
      await delay(2200)
    } finally { proc.kill('SIGCONT') }
    for (let i=0; i<80 && (s.resumes.length === resumed || s.snapshotRequests() <= requests); i++) await delay(200)
    assert(s.resumes.length > resumed && s.resumes.at(-1).startsWith(s.snapshot.server_epoch+':'))
    assert(s.snapshotRequests() > requests && s.connected())
    check('suspend simulation, SSE resume and replayed update',true)
    await delay(1200*scale)
  }
  const closed = once(proc,'exit')
  await click(box,-38)
  const [code] = await Promise.race([closed,delay(7000,[null],{ref:false})])
  assert.equal(code,0,'vector close button')
  check('close',code)
  writeFileSync(join(shots,'native-'+tag+'.json'), JSON.stringify(report,null,2)+'\n')
}

try {
  await startDesktop()
  if (probe) {
    const child = launch(process.execPath, ['audit/native.mjs'], { env })
    const [code] = await once(child,'exit')
    assert.equal(code,0)
  } else {
    await exercise()
  }
} catch (error) {
  if (!probe) grab(resolve('.tools','failure-'+tag+'.png'))
  console.error('Last window geometry',geometry())
  throw error
} finally {
  for (const child of children.reverse()) {
    if (child.exitCode !== null || child.signalCode) continue
    const exited = once(child,'exit')
    child.kill('SIGTERM')
    await Promise.race([exited,delay(2500,null,{ref:false})])
    if (child.exitCode === null && !child.signalCode) child.kill('SIGKILL')
  }
  await s.stop()
}
