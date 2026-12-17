import { spawn } from 'node:child_process'
import { once } from 'node:events'
import assert from 'node:assert/strict'
import { loopbackTLS } from './tls.mjs'
import { session } from './session.mjs'

const s = await session()
let server
try {
  const env = { ...process.env, OBSERVER_PROBE_URL:s.url, OBSERVER_PROBE_CONFIG:s.dir }
  if (process.env.OBSERVER_AUDIT_TLS === '1') {
    server = await loopbackTLS(s.dir, s.proxy)
    env.OBSERVER_PROBE_TLS_PORT = String(server.address().port)
  }
  const child = spawn('cargo', [
    'test', '--manifest-path', 'src-tauri/Cargo.toml', '--locked',
    '--features', 'native-probe,custom-protocol', 'webkit_isolation', '--', '--test-threads=1', '--nocapture',
  ], {
    stdio: ['ignore', 'pipe', 'inherit'],
    env,
  })
  let output = ''
  let injected = false
  child.stdout.on('data', chunk => {
    output += chunk.toString()
    process.stdout.write(chunk)
    if (!injected && output.includes('Bundled main loaded real snapshot')) {
      injected = true
      s.disconnect()
      s.addEvent()
    }
  })
  const [code] = await once(child, 'exit')
  process.exitCode = code ?? 1
  if (code === 0) {
    assert(injected && s.resumes.some(id => id.startsWith(s.snapshot.server_epoch + ':')))
    console.log('PASS Rust sent Last-Event-ID to the authenticated observer after disconnect')
  }
} finally {
  server?.closeAllConnections()
  server?.close()
  await s.stop()
}
