import assert from 'node:assert/strict';
import {execFileSync} from 'node:child_process';
import {createHash, randomBytes} from 'node:crypto';
import {once} from 'node:events';
import {mkdtemp, readFile, rm, writeFile} from 'node:fs/promises';
import {createServer as httpServer} from 'node:http';
import {createServer as httpsServer, request as httpsRequest} from 'node:https';
import {createRequire} from 'node:module';
import {extname, join} from 'node:path';
import {setTimeout as delay} from 'node:timers/promises';
import {bridge} from './bridge.mjs';
import {checkLinuxRuntime, startPipe} from './pipe.mjs';

const content = new Map(Object.entries({'.css': 'text/css', '.html': 'text/html', '.js': 'text/javascript',
  '.json': 'application/json', '.svg': 'image/svg+xml', '.png': 'image/png', '.avif': 'image/avif',
  '.md': 'text/plain'}));
const inspectorDigest = 'e5ae9e7c4a5b1c29dd0576c42cbb17eebd6a2dab7a6e08438f8c424a71b9752a';
const sha256 = value => createHash('sha256').update(value).digest('hex');
const targetCookie = 'probeCookie=synthetic-cookie-value';

const targetScript = `
const sample = document.querySelector('#sample');
localStorage.setItem('probe-storage', 'synthetic-storage-value');
// The main document response seeds the HttpOnly fixture cookie.
console.log(location.pathname === '/next' ? 'synthetic console log: second document' : 'synthetic console log: initial document');
window.runFixture = function runFixture() {
  const message = 'synthetic-source-breakpoint';
  sample.dataset.breakpoint = message;
};
window.requestFixture = () => fetch('/response').then(response => response.text());
window.startFixtureWorker = () => {
  const worker = new Worker('/worker.js');
  worker.onmessage = event => sample.dataset.worker = event.data;
};
`;

function reply(response, status, data = '', type = 'text/plain') {
  response.writeHead(status, {'Content-Type': type, 'X-Content-Type-Options': 'nosniff', 'Cache-Control': 'no-store'});
  response.end(data);
}

function targetHTTP(request, response) {
  const path = request.url;
  if (path === '/target.js') return reply(response, 200, targetScript, 'text/javascript');
  if (path === '/response') return reply(response, 200, 'synthetic-network-response');
  if (path === '/cookie-check') {
    return reply(response, request.headers.cookie?.split(/;\s*/).includes(targetCookie) ? 204 : 409);
  }
  if (path === '/style.css') return reply(response, 200, '#sample { color: rgb(12, 34, 56); }', 'text/css');
  if (path === '/worker.js') return reply(response, 200, `postMessage('synthetic-worker-result');`, 'text/javascript');
  if (path === '/frame') return reply(response, 200, '<!doctype html><p>Synthetic owned iframe</p>', 'text/html');
  if (!['/', '/next'].includes(path)) return reply(response, 404);
  const next = path === '/next';
  response.setHeader('Set-Cookie', `${targetCookie}; HttpOnly; SameSite=Strict; Path=/`);
  response.setHeader('X-Frame-Options', 'DENY');
  response.setHeader('Content-Security-Policy', "default-src 'self'; frame-ancestors 'none'; sandbox allow-same-origin allow-scripts");
  reply(response, 200, `<!doctype html><meta name="viewport" content="width=device-width, initial-scale=1"><title>${next ? 'Captured next page' : 'Captured initial page'}</title>
    <link rel="stylesheet" href="/style.css"><h1 id="sample">${next ? 'Second' : 'Hosted'} fixture</h1>
    <input type="file" id="host-file"><iframe src="/frame" title="Owned child frame"></iframe>
    <script src="/target.js"></script>`, 'text/html');
}

async function listen(server) {
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  return `127.0.0.1:${server.address().port}`;
}

async function tlsFiles(privateDir) {
  const key = join(privateDir, 'key.pem');
  const cert = join(privateDir, 'cert.pem');
  const config = join(privateDir, 'openssl.cnf');
  await writeFile(config, `[req]
prompt = no
distinguished_name = fixture_name
x509_extensions = fixture_extensions
[fixture_name]
CN = 127.0.0.1
[fixture_extensions]
subjectAltName = IP:127.0.0.1
`, {mode: 0o600});
  execFileSync('openssl', ['req', '-x509', '-newkey', 'rsa:2048', '-nodes', '-days', '1',
    '-config', config, '-keyout', key, '-out', cert],
  {stdio: 'ignore'});
  return Promise.all([readFile(key), readFile(cert)]).then(([key, cert]) => ({key, cert}));
}

const viewerScript = `
const frame = document.querySelector('iframe');
const render = document.querySelector('img');
const current = document.querySelector('output');
async function update() {
  try {
    const response = await fetch('/capture');
    if (!response.ok) return;
    const capture = await response.json();
    render.src = 'data:image/png;base64,' + capture.image;
    await render.decode();
    render.dataset.target = capture.target;
    render.dataset.sequence = capture.sequence;
    current.textContent = capture.title;
  } finally { setTimeout(update, 650); }
}
for (const button of document.querySelectorAll('button')) {
  button.onclick = async () => {
    if (button.id === 'reconnect') {
      await fetch('/disconnect', {method: 'POST'});
      frame.src = frame.dataset.src + '&restart=' + Date.now();
    } else {
      await fetch('/' + button.id, {method: 'POST'});
    }
  };
}
void update();
`;

export async function startFixture(source, executable, scratch) {
  const owned = httpServer(targetHTTP);
  const credentials = randomBytes(32).toString('hex');
  const credentialCookie = `hy_fixture=${credentials}`;
  const require = createRequire(join(source, 'package.json'));
  const {WebSocket, WebSocketServer} = require('ws');
  const ws = new WebSocketServer({noServer: true, maxPayload: 128 * 1024});
  const generated = process.env.BROWSER_DEVTOOLS_BUNDLE;
  assert(generated, 'Run this fixture through run.sh');
  const digest = sha256(await readFile(join(generated, 'devtools.tar.gz')));
  const manifest = JSON.parse(await readFile(join(generated, 'manifest.json'), 'utf8'));
  const inventory = new Map(Object.entries(manifest.files).filter(([name]) => name.startsWith('front_end/')));
  const inspectorPath = join(generated, 'front_end/inspector.html');
  const inspector = await readFile(inspectorPath, 'utf8');
  assert.equal(sha256(inspector), inspectorDigest);
  const app = await readFile(join(generated, 'front_end/devtools_app.html'), 'utf8');
  assert.equal(sha256(app), 'd6f50175f746aa3b5ad713c0cdf7947ef943164d23d54e074fe4523021be309a');
  const cspMeta = /<meta\s+http-equiv="Content-Security-Policy"\s+content="[^"]+">/g;
  assert.equal([...inspector.matchAll(cspMeta)].length, 1);
  assert.equal([...app.matchAll(cspMeta)].length, 1);
  const privateDir = await mkdtemp(join(scratch, 'fixture-'));
  let pipe, control, hosted, authority, origin, prefix, websocket, targetOrigin;
  let alive = true;
  let lease = 0;
  let captureSequence = 0;
  const observed = new Set();
  const trace = (method, accepted) => {
    observed.add(method);
    if (process.env.FIXTURE_TRACE) console.log('CDP', method, accepted ?? '');
  };
  const cookie = request => request.headers.cookie?.split(/;\s*/).includes(credentialCookie);
  const checkHost = request => request.headers.host === authority;
  const renderer = (method, params) => pipe.command(method, params, control);
  async function checkTargetCookie() {
    const {result, exceptionDetails} = await renderer('Runtime.evaluate', {
      expression: "fetch('/cookie-check', {credentials: 'same-origin', cache: 'no-store'}).then(response => response.status)",
      awaitPromise: true,
      returnByValue: true,
    });
    assert.equal(exceptionDetails, undefined, 'Renderer could not reach its same-origin cookie check');
    const {cookies} = await renderer('Network.getCookies', {urls: [`${targetOrigin}/`]});
    const seeded = cookies.some(cookie => `${cookie.name}=${cookie.value}` === targetCookie &&
      cookie.httpOnly && cookie.sameSite === 'Strict' && cookie.path === '/');
    console.log(`Renderer cookie control: same-origin request HTTP ${result.value}; ` +
      `direct Network.getCookies returned ${cookies.length} cookie(s), expected fixture cookie present: ${seeded}`);
    assert.equal(result.value, 204, 'Renderer did not send the cookie set by the fixture document');
    assert(seeded, 'Renderer sent the fixture cookie, but direct Network.getCookies did not return it');
  }
  const navigate = async path => {
    const result = await renderer('Page.navigate', {url: `${targetOrigin}${path}`});
    assert.equal(result.errorText, undefined);
    for (let attempt = 0; attempt < 50; attempt++) {
      const {result} = await renderer('Runtime.evaluate', {expression: 'document.readyState === "complete" && location.pathname', returnByValue: true});
      if (result.value === path) return;
      await delay(80);
    }
    throw new Error('Synthetic page did not load');
  };
  const reload = ignoreCache => renderer('Page.reload', {ignoreCache});
  const terminateViewers = () => { for (const socket of ws.clients) socket.terminate(); };
  const revoke = () => { lease++; terminateViewers(); };

  async function requestHTTP(request, response) {
    if (!checkHost(request)) return reply(response, 403);
    if (!alive || !cookie(request)) return reply(response, 401);
    const path = new URL(request.url, origin).pathname;
    if (request.method === 'POST') {
      if (request.headers.origin !== origin) return reply(response, 403);
      if (path === '/next') await navigate('/next');
      else if (path === '/disconnect') revoke();
      else if (path === '/logout') { alive = false; revoke(); }
      else return reply(response, 404);
      return reply(response, 204);
    }
    if (request.method !== 'GET') return reply(response, 405);
    if (path === '/viewer') {
      const link = `${prefix}devtools_app.html?wss=${authority}/inspect&amp;can_dock=true&amp;dockSide=right`;
      response.setHeader('Content-Security-Policy', "default-src 'self'; frame-src 'self'; img-src data:; frame-ancestors 'none'");
      return reply(response, 200, `<!doctype html><meta charset="utf-8"><title>Hosted DevTools probe</title>
        <button id="next">Next</button><button id="reconnect">Reconnect</button><output></output>
        <div><img width="300" alt="Renderer capture"><iframe title="Hosted DevTools" width="1090" height="750"
        src="${link}" data-src="${link}"></iframe></div><script src="/viewer.js"></script>`, 'text/html');
    }
    if (path === '/viewer.js') return reply(response, 200, viewerScript, 'text/javascript');
    if (path === '/capture') {
      const {result} = await renderer('Runtime.evaluate', {expression: 'document.title', returnByValue: true});
      const image = await renderer('Page.captureScreenshot', {format: 'png', fromSurface: true});
      return reply(response, 200, JSON.stringify({title: result.value, target: pipe.primary, sequence: ++captureSequence, image: image.data}), 'application/json');
    }
    if (!path.startsWith(prefix)) return reply(response, 404);
    const relative = `front_end/${path.slice(prefix.length)}`;
    if (!inventory.has(relative)) return reply(response, 404);
    const type = content.get(extname(relative));
    if (!type) return reply(response, 415);
    if (['front_end/inspector.html', 'front_end/devtools_app.html'].includes(relative)) {
      response.setHeader('Content-Security-Policy', `default-src 'self'; connect-src 'self' wss://${authority}/inspect; ` +
        "script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; frame-src 'self' data:; " +
        "object-src 'none'; base-uri 'none'; frame-ancestors 'self'; form-action 'none'; worker-src 'self' blob:");
      const html = relative === 'front_end/inspector.html' ? inspector : app;
      return reply(response, 200, html.replace(cspMeta, ''), type);
    }
    const data = await readFile(join(generated, relative));
    assert.equal(sha256(data), inventory.get(relative));
    reply(response, 200, data, type);
  }

  async function close() {
    terminateViewers();
    const serverClosures = [hosted, owned].filter(Boolean).map(server => new Promise(resolve => server.close(resolve)));
    await Promise.all([...serverClosures, pipe?.close()]);
    await rm(privateDir, {recursive: true, force: true});
  }

  try {
    targetOrigin = `http://${await listen(owned)}`;
    pipe = await startPipe(executable, join(privateDir, 'profile'));
    const {sessionId} = await pipe.command('Target.attachToTarget', {targetId: pipe.primary, flatten: true});
    control = sessionId;
    await renderer('Page.enable', {});
    await renderer('Page.setInterceptFileChooserDialog', {enabled: true});
    await pipe.command('Browser.setDownloadBehavior', {behavior: 'deny'});
    await navigate('/');
    await checkLinuxRuntime(pipe);
    hosted = httpsServer(await tlsFiles(privateDir), (request, response) => {
      requestHTTP(request, response).catch(error => {
        console.error('Fixture request:', error.message);
        if (!response.headersSent) reply(response, 500);
        else response.destroy();
      });
    });
    hosted.on('upgrade', (request, socket, head) => {
      if (!checkHost(request) || request.headers.origin !== origin || !alive || !cookie(request) ||
          request.url !== '/inspect' || ws.clients.size !== 0) {
        socket.end('HTTP/1.1 403 Forbidden\r\nConnection: close\r\n\r\n');
        return;
      }
      const admitted = lease;
      ws.handleUpgrade(request, socket, head, client => {
        void bridge(pipe, client, targetOrigin, () => alive && admitted === lease, reload, trace);
      });
    });
    authority = await listen(hosted);
    origin = `https://${authority}`;
    websocket = `wss://${authority}/inspect`;
    prefix = `/devtools/${digest}/`;
  } catch (error) {
    try {
      await close();
    } catch (cleanupError) {
      throw new AggregateError([error, cleanupError], 'Hosted fixture startup and cleanup failed');
    }
    throw error;
  }

  async function checkAuthorization() {
    const upload = join(privateDir, 'invented-upload.txt');
    await writeFile(upload, 'synthetic upload file', {mode: 0o600});
    const {result: center} = await renderer('Runtime.evaluate', {
      expression: `(() => {const r = document.querySelector('#host-file').getBoundingClientRect();
        return {x: r.x + 25, y: r.y + r.height / 2};})()`, returnByValue: true,
    });
    const observedChooser = AbortSignal.timeout(4000);
    const listenForChooser = async () => {
      for (;;) {
        const [event] = await once(pipe.events, 'protocol', {signal: observedChooser});
        if (event.sessionId === control && event.method === 'Page.fileChooserOpened') return event.params;
      }
    };
    const chooser = listenForChooser();
    await renderer('Input.dispatchMouseEvent', {...center.value, type: 'mousePressed', button: 'left', clickCount: 1});
    await renderer('Input.dispatchMouseEvent', {...center.value, type: 'mouseReleased', button: 'left', clickCount: 1});
    const chooserInfo = await chooser;
    const {result: fileCount} = await renderer('Runtime.evaluate', {
      expression: "document.querySelector('#host-file').files.length", returnByValue: true,
    });
    assert.equal(fileCount.value, 0);
    console.log('Renderer intercepted a trusted file chooser with an empty selection');
    revoke();
    const user = {'Cookie': credentialCookie, 'Origin': origin};
    const connect = headers => new WebSocket(websocket, {headers, rejectUnauthorized: false});
    for (const headers of [{'Origin': origin}, {...user, Origin: 'https://example.invalid'}, {Cookie: credentialCookie}]) {
      const rejected = connect(headers);
      const [error] = await once(rejected, 'error');
      assert.match(error.message, /403/);
    }
    const inspectorSocket = connect(user);
    await once(inspectorSocket, 'open');
    const peer = connect(user);
    assert.match((await once(peer, 'error'))[0].message, /403/);
    let id = 0;
    const messages = [];
    inspectorSocket.on('message', data => messages.push(JSON.parse(data)));
    async function waitForMessage(predicate) {
      const signal = AbortSignal.timeout(6000);
      for (;;) {
        const received = messages.find(predicate);
        if (received) return received;
        await once(inspectorSocket, 'message', {signal});
      }
    }
    const message = (method, params = {}, sessionId) => {
      const current = ++id;
      inspectorSocket.send(JSON.stringify({id: current, method, params, sessionId}));
      return waitForMessage(response => response.id === current);
    };
    async function acceptedResult(method, params = {}) {
      const response = await message(method, params);
      assert.equal(response.error, undefined, `${method}: ${response.error?.message}`);
      return response.result;
    }
    async function denied(method, params, session) {
      const response = await message(method, params, session);
      assert.equal(response.error?.message, 'Outside fixture inspector policy', method);
    }
    const {frame} = (await acceptedResult('Page.getFrameTree')).frameTree;
    assert.equal(new URL(frame.url).origin, targetOrigin);
    await acceptedResult('Runtime.enable');
    const rootContext = await waitForMessage(event => event.method === 'Runtime.executionContextCreated' &&
      event.params.context.auxData?.isDefault && event.params.context.auxData.frameId === frame.id);
    const context = rootContext.params.context;
    const accepted = await acceptedResult('Runtime.evaluate', {expression: 'document.title', contextId: context.id, returnByValue: true});
    assert.equal(accepted.result.value, 'Captured next page');
    await denied('Runtime.evaluate', {expression: 'document.title', contextId: context.id + 1000000});
    assert(context.uniqueId);
    const trusted = await acceptedResult('Runtime.evaluate', {expression: '1 + 1', uniqueContextId: context.uniqueId, returnByValue: true});
    assert.equal(trusted.result.value, 2);
    await denied('Runtime.evaluate', {expression: '1 + 1', uniqueContextId: 'unknown-fixture-context'});
    const cspBlocked = await acceptedResult('Runtime.evaluate', {expression: 'eval("1")', contextId: context.id,
      allowUnsafeEvalBlockedByCSP: true, returnByValue: true});
    assert.match(cspBlocked.exceptionDetails.exception.description, /Content Security Policy/);
    console.log('Bridge: known numeric and unique contexts accepted, unknown contexts and CSP bypass denied');

    await acceptedResult('Network.enable');
    const fetchFixture = async () => {
      const boundary = messages.length;
      const result = await acceptedResult('Runtime.evaluate', {expression: 'window.requestFixture()', awaitPromise: true, returnByValue: true});
      assert.equal(result.result.value, 'synthetic-network-response');
      const {params} = await waitForMessage((event, index) => index >= boundary && event.method === 'Network.responseReceived' &&
        event.params.response.url === `${targetOrigin}/response`);
      await waitForMessage(event => event.method === 'Network.loadingFinished' && event.params.requestId === params.requestId);
      const body = await acceptedResult('Network.getResponseBody', {requestId: params.requestId});
      assert.equal(body.body, 'synthetic-network-response');
      return params.requestId;
    };
    const storageForFrame = async () => {
      const {storageKey} = await acceptedResult('Storage.getStorageKey', {frameId: frame.id});
      const storageId = {storageKey, isLocalStorage: true};
      const storage = await acceptedResult('DOMStorage.getDOMStorageItems', {storageId});
      assert.deepEqual(storage.entries, [['probe-storage', 'synthetic-storage-value']]);
      return storageId;
    };
    const requestId = await fetchFixture();
    const storageId = await storageForFrame();
    const {targetId} = await pipe.command('Target.createTarget', {url: 'about:blank'});
    try {
      for (const [method, params, session] of [
        ['Target.getTargets'], ['Target.createTarget', {url: 'about:blank'}],
        ['Target.attachToTarget', {targetId, flatten: true}], ['Target.getTargetInfo', {targetId}],
        ['Page.getFrameTree', {}, 'guess'],
        ['DOM.setFileInputFiles', {files: [upload], backendNodeId: chooserInfo.backendNodeId}],
        ['Page.navigate', {url: 'file:///example-fixture'}], ['Page.disable'], ['Network.setBypassServiceWorker', {bypass: true}],
        ['Page.setInterceptFileChooserDialog', {enabled: false}], ['Browser.setDownloadBehavior', {behavior: 'allow'}],
        ['Emulation.setDeviceMetricsOverride', {width: 99999, height: 200, mobile: true, deviceScaleFactor: 1}],
        ['Network.getCookies', {urls: ['https://example.invalid/']}], ['Storage.getStorageKey', {frameId: 'unknown'}],
        ['DOMStorage.getDOMStorageItems', {storageId: {securityOrigin: 'https://example.invalid', isLocalStorage: true}}],
      ]) await denied(method, params, session);
      const reloadBoundary = messages.length;
      await acceptedResult('Page.reload');
      await waitForMessage((event, index) => index >= reloadBoundary && event.method === 'Page.frameNavigated' && event.params.frame.id === frame.id &&
        event.params.frame.loaderId !== frame.loaderId);
      await denied('Runtime.evaluate', {expression: 'document.title', uniqueContextId: context.uniqueId});
      await denied('Network.getResponseBody', {requestId});
      await denied('DOMStorage.getDOMStorageItems', {storageId});
      const freshContext = await waitForMessage((event, index) => index >= reloadBoundary &&
        event.method === 'Runtime.executionContextCreated' && event.params.context.uniqueId !== context.uniqueId &&
        event.params.context.auxData?.isDefault && event.params.context.auxData.frameId === frame.id);
      await waitForMessage((event, index) => index >= reloadBoundary && event.method === 'Page.loadEventFired');
      const ready = await acceptedResult('Runtime.evaluate', {expression: 'document.title',
        uniqueContextId: freshContext.params.context.uniqueId, returnByValue: true});
      assert.equal(ready.result.value, 'Captured next page');
      assert.notEqual(await fetchFixture(), requestId);
      assert.deepEqual(await storageForFrame(), storageId);
      console.log('Bridge: navigation revoked prior context, request and storage grants and allowed new document grants');
      const closed = once(inspectorSocket, 'close');
      await new Promise((resolve, reject) => {
        const request = httpsRequest(`${origin}/logout`, {method: 'POST', headers: user, rejectUnauthorized: false}, res => {
          res.resume();
          if (res.statusCode !== 204) {
            reject(new Error(`Fixture logout returned HTTP ${res.statusCode}`));
            return;
          }
          res.once('error', reject);
          res.once('end', resolve);
        });
        request.setTimeout(6000, () => request.destroy(new Error('Fixture logout timed out')));
        request.on('error', reject);
        request.end();
      });
      await closed;
      assert.match((await once(connect(user), 'error'))[0].message, /403/);
      console.log('Bridge: cookie/Origin, exclusive lease, unrelated target, scope parameters, dangerous commands and logout verified');
    } finally {
      inspectorSocket.terminate();
      await pipe.command('Target.closeTarget', {targetId});
    }
  }

  return {origin, websocket, viewer: `${origin}/viewer`, credential: credentials, target: pipe.primary, checkAuthorization, close, observed,
    checkTargetCookie,
    evaluate: async expression => (await renderer('Runtime.evaluate', {expression, returnByValue: true})).result.value,
    reset: async () => { revoke(); alive = true; await navigate('/'); }};
}
