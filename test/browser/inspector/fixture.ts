import { cp, mkdir, symlink } from 'node:fs/promises'
import { createServer, type ServerResponse } from 'node:http'
import { once } from 'node:events'
import type { AddressInfo } from 'node:net'
import { basename, join, resolve } from 'node:path'
import { expect, type APIRequestContext } from '../../../web/node_modules/@playwright/test/index.mjs'

const script = `
const sample = document.querySelector('#sample');
localStorage.setItem('probe-storage', 'synthetic-storage-value');
// The main document also sets an HttpOnly cookie.
console.log('fixture document: ' + location.pathname);
window.runFixture = function runFixture() {
  const message = 'synthetic-source-breakpoint';
  sample.dataset.breakpoint = message;
};
window.requestFixture = () => fetch('/response').then(response => response.text());
window.startFixtureWorker = () => new Promise(resolve => {
  window.worker = new Worker('/worker.js');
  window.worker.onmessage = event => {
    sample.dataset.worker = event.data;
    resolve(event.data);
  };
});
`

function reply(response: ServerResponse, type: string, body: string) {
  response.setHeader('Content-Type', type)
  response.setHeader('Cache-Control', 'no-store')
  response.end(body)
}

export async function startFixture() {
  let workerReady = false
  const server = createServer((request, response) => {
    switch (request.url?.split('?', 1)[0]) {
      case '/target.js': return reply(response, 'text/javascript', script)
      case '/response': return reply(response, 'text/plain', 'synthetic-network-response')
      case '/style.css': return reply(response, 'text/css', '#sample { color: rgb(12, 34, 56); } body::after { content: ""; display: block; width: 2px; height: 2px; animation: marker 1s infinite alternate; } @keyframes marker { from { background: #222; } to { background: #ccc; } }')
      case '/worker.js':
        return reply(response, 'text/javascript',
          "globalThis.fixtureValue = 'synthetic-worker-result'; postMessage(fixtureValue); fetch('/worker-ready');")
      case '/worker-ready':
        workerReady = true
        return reply(response, 'text/plain', 'ready')
      case '/frame': return reply(response, 'text/html', '<!doctype html><p>Synthetic owned frame</p>')
      case '/':
      case '/next': {
        const title = request.url === '/next' ? 'Second fixture' : 'Hosted fixture'
        response.setHeader('Set-Cookie', 'probeCookie=synthetic-cookie-value; HttpOnly; SameSite=Strict; Path=/')
        response.setHeader('X-Frame-Options', 'DENY')
        response.setHeader('Content-Security-Policy', "default-src 'self'; frame-ancestors 'none'")
        return reply(response, 'text/html', `<!doctype html><meta name="viewport" content="width=device-width, initial-scale=1">
          <title>${title}</title><link rel="stylesheet" href="/style.css"><h1 id="sample">${title}</h1>
          <iframe src="/frame" title="Owned child frame"></iframe><script src="/target.js"></script>`)
      }
      default:
        response.writeHead(404).end()
    }
  })
  server.listen(0, '127.0.0.1')
  await once(server, 'listening')
  const { port } = server.address() as AddressInfo
  return {
    origin: `http://127.0.0.1:${port}`,
    workerReady: () => workerReady,
    close: () => new Promise<void>((done, reject) => server.close((error) => error ? reject(error) : done())),
  }
}

export async function prepareRuntime(api: APIRequestContext, baseURL: string, dataDir: string) {
  const runtimeAPI = baseURL + '/api/browser/runtime'
  const response = await api.get(runtimeAPI)
  expect(response.ok()).toBeTruthy()
  const { offered } = await response.json()
  expect(offered).toBeTruthy()
  if (process.env.SESSIONBAY_INSPECTOR_RUNTIME || process.env.SESSIONBAY_INSPECTOR_FRONTEND) {
    await stageRuntime(dataDir, offered)
    return
  }

  const install = await api.post(runtimeAPI + '/install', {
    data: { version: offered },
    headers: { Origin: baseURL },
  })
  expect(install.status()).toBe(202)
  await expect.poll(async () => (await (await api.get(runtimeAPI)).json()).job.running, {
    timeout: 610_000,
    intervals: [500, 1000, 3000],
  }).toBe(false)
  const installed = await (await api.get(runtimeAPI)).json()
  expect(installed.job.error).toBeFalsy()
  expect(installed.usable).toBe(true)
}

async function stageRuntime(dataDir: string, version: string) {
  const runtime = process.env.SESSIONBAY_INSPECTOR_RUNTIME
  const frontend = process.env.SESSIONBAY_INSPECTOR_FRONTEND
  if (!runtime || !frontend) {
    throw new Error('Set SESSIONBAY_INSPECTOR_RUNTIME and SESSIONBAY_INSPECTOR_FRONTEND to the verified native runtime and matched archive')
  }
  const root = join(dataDir, 'browser', 'runtime')
  const release = join(root, `release-${version}-fixture`)
  await mkdir(root, { recursive: true })
  await cp(resolve(runtime), release, { recursive: true, verbatimSymlinks: true })
  await cp(resolve(frontend), join(release, 'devtools.tar.gz'))
  await symlink(basename(release), join(root, 'active'))
}
