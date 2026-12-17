import { execFileSync } from 'node:child_process'
import { once } from 'node:events'
import { readFileSync, writeFileSync } from 'node:fs'
import { createServer } from 'node:https'
import { join } from 'node:path'
import { pathToFileURL } from 'node:url'

// Both native and default transport tests use an ephemeral CA, never system trust.
export async function loopbackTLS(dir, handler) {
  const command = args => execFileSync('openssl', args, { cwd: dir, stdio: 'pipe' })
  const key = ['-newkey', 'ec', '-pkeyopt', 'ec_paramgen_curve:prime256v1', '-nodes']
  command(['req', '-x509', '-new', ...key, '-days', '1', '-subj', '/CN=Observer audit root',
    '-addext', 'basicConstraints=critical,CA:TRUE', '-keyout', 'ca.key', '-out', 'ca.pem'])
  command(['req', '-new', ...key, '-subj', '/CN=probe.observer-test.ts.net',
    '-keyout', 'leaf.key', '-out', 'leaf.csr'])
  writeFileSync(join(dir, 'extensions'), 'basicConstraints=critical,CA:FALSE\nsubjectAltName=DNS:probe.observer-test.ts.net\nextendedKeyUsage=serverAuth\n')
  command(['x509', '-req', '-in', 'leaf.csr', '-CA', 'ca.pem', '-CAkey', 'ca.key', '-set_serial', '2',
    '-out', 'leaf.pem', '-days', '1', '-extfile', 'extensions'])
  const server = createServer({ key: readFileSync(join(dir, 'leaf.key')), cert: readFileSync(join(dir, 'leaf.pem')) }, handler)
  server.listen(0, '127.0.0.1')
  await once(server, 'listening')
  return server
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) {
  const server = await loopbackTLS(process.cwd(), (_, response) => response.end('{"server_epoch":"test"}'))
  process.stdin.on('end', () => {
    server.close()
    server.closeAllConnections()
  }).resume()
  console.log(server.address().port)
}
