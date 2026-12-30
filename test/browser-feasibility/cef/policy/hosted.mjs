import assert from 'node:assert/strict';
import {createHash, randomBytes} from 'node:crypto';
import {once} from 'node:events';
import {readFile} from 'node:fs/promises';
import {createServer} from 'node:http';
import {createRequire} from 'node:module';
import {extname, join} from 'node:path';
import {bridge} from '../../hosted-devtools/bridge.mjs';

const web = createRequire(new URL('../../../../web/package.json', import.meta.url));
const {chromium} = web('playwright');
const {expect} = web('@playwright/test');
const contentTypes = new Map(Object.entries({'.css': 'text/css', '.html': 'text/html',
  '.js': 'text/javascript', '.json': 'application/json', '.svg': 'image/svg+xml',
  '.png': 'image/png', '.avif': 'image/avif', '.md': 'text/plain'}));
const digestOf = bytes => createHash('sha256').update(bytes).digest('hex');
const cspMeta = /<meta\s+http-equiv="Content-Security-Policy"\s+content="[^"]+">/g;
const entries = new Set(['front_end/devtools_app.html', 'front_end/inspector.html']);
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
document.querySelector('#reconnect').onclick = async () => {
  const result = await fetch('/disconnect', {method:'POST'});
  if (result.ok) frame.src = frame.dataset.src + '&restart=' + Date.now();
};
void update();`;

function reply(response, status, bytes = '', type = 'text/plain') {
  response.writeHead(status, {'Content-Type': type, 'X-Content-Type-Options': 'nosniff', 'Cache-Control': 'no-store'});
  response.end(bytes);
}

export async function checkHosted({archiveSha, bundle, source, inspected, page, pipe}) {
  const manifest = JSON.parse(await readFile(join(bundle, 'manifest.json'), 'utf8'));
  const inventory = new Map(Object.entries(manifest.files));
  const wsRequire = createRequire(join(source, 'package.json'));
  assert(['8.18.3', '8.21.0'].includes(wsRequire('ws/package.json').version));
  const {WebSocketServer} = wsRequire('ws');
  const websocket = new WebSocketServer({noServer: true, maxPayload: 128 * 1024});
  const credential = randomBytes(32).toString('hex');
  const cookie = request => request.headers.cookie?.split(/;\s*/).includes(`hy_fixture=${credential}`);
  const prefix = `/devtools/${archiveSha}/`;
  const observed = new Set();
  let sequence = 0;
  let lease = 0;
  let host;
  const server = createServer((request, response) => {
    serve(request, response).catch(error => {
      console.error('Hosted fixture serve:', error.message);
      if (!response.headersSent) reply(response, 500);
      else response.destroy();
    });
  });

  async function serve(request, response) {
    if (request.headers.host !== host || !cookie(request)) return reply(response, 401);
    const url = new URL(request.url, `http://${host}`);
    if (request.method === 'POST' && url.pathname === '/disconnect') {
      if (request.headers.origin !== `http://${host}`) return reply(response, 403);
      lease++;
      for (const client of websocket.clients) client.terminate();
      return reply(response, 204);
    }
    if (request.method !== 'GET') return reply(response, 405);
    if (url.pathname === '/viewer') {
      const link = `${prefix}devtools_app.html?ws=${host}/inspect&amp;can_dock=true&amp;dockSide=right`;
      response.setHeader('Content-Security-Policy', "default-src 'self'; img-src data:; frame-ancestors 'none'");
      return reply(response, 200, `<!doctype html><title>Hosted M150 fixture</title>
        <button id="reconnect">Reconnect</button><output></output><div>
        <img alt="Inspected page capture" width="240"><iframe title="Inspector" src="${link}" data-src="${link}"
        width="1100" height="740"></iframe></div><script src="/viewer.js"></script>`, 'text/html');
    }
    if (url.pathname === '/viewer.js') return reply(response, 200, viewerScript, 'text/javascript');
    if (url.pathname === '/capture') {
      const title = await page.evaluate('document.title');
      const png = await page.command('Page.captureScreenshot', {format: 'png', fromSurface: true});
      return reply(response, 200, JSON.stringify({title, target: pipe.primary, sequence: ++sequence, image: png.data}),
        'application/json');
    }
    if (!url.pathname.startsWith(prefix)) return reply(response, 404);
    const relative = 'front_end/' + url.pathname.slice(prefix.length);
    const type = contentTypes.get(extname(relative));
    if (!inventory.has(relative) || !type) return reply(response, 404);
    let bytes = await readFile(join(bundle, relative));
    assert.equal(digestOf(bytes), inventory.get(relative));
    if (entries.has(relative)) {
      const html = bytes.toString('utf8');
      assert.equal([...html.matchAll(cspMeta)].length, 1);
      response.setHeader('Content-Security-Policy', `default-src 'self'; connect-src 'self' ws://${host}/inspect; ` +
        "script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; frame-src 'self' data:; " +
        "object-src 'none'; base-uri 'none'; frame-ancestors 'self'; form-action 'none'; worker-src 'self' blob:");
      bytes = html.replace(cspMeta, '');
    }
    reply(response, 200, bytes, type);
  }

  server.on('upgrade', (request, socket, head) => {
    if (request.url !== '/inspect' || request.headers.host !== host ||
        request.headers.origin !== `http://${host}` || !cookie(request) || websocket.clients.size) {
      socket.end('HTTP/1.1 403 Forbidden\r\nConnection: close\r\n\r\n');
      return;
    }
    const attachedLease = lease;
    websocket.handleUpgrade(request, socket, head, client => {
      void bridge(pipe, client, inspected, () => attachedLease === lease,
        () => page.command('Page.reload'), method => observed.add(method));
    });
  });
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  host = '127.0.0.1:' + server.address().port;
  try {
    const browser = await chromium.launch({chromiumSandbox: true});
    try {
      await openInspector(browser, `http://${host}`, credential, {pipe, page, inspected, observed});
    } finally {
      await browser.close();
    }
  } finally {
    for (const client of websocket.clients) client.terminate();
    await new Promise(resolve => websocket.close(resolve));
    await new Promise(resolve => server.close(resolve));
  }
}

async function openInspector(browser, origin, credential, fixture) {
  const {pipe, page, inspected} = fixture;
  const context = await browser.newContext({viewport: {width: 1440, height: 850}});
  const viewer = await context.newPage();
  viewer.setDefaultTimeout(7000);
  try {
    assert.equal((await context.request.get(origin + '/viewer')).status(), 401);
    await context.addCookies([{name: 'hy_fixture', value: credential, url: origin, httpOnly: true, sameSite: 'Strict'}]);
    const websocket = origin.replace(/^http/, 'ws') + '/inspect';
    const socket = viewer.waitForEvent('websocket', ws => ws.url() === websocket);
    assert.equal((await viewer.goto(origin + '/viewer', {waitUntil: 'domcontentloaded'})).status(), 200);
    await socket;
    const inspector = viewer.frameLocator('iframe');
    const tab = name => inspector.getByRole('tab', {name, exact: true});
    const image = viewer.getByRole('img', {name: 'Inspected page capture'});
    await expect(tab('Elements')).toBeVisible();
    await expect(image).toHaveAttribute('data-target', pipe.primary);
    await expect.poll(() => image.evaluate(img => img.naturalWidth)).toBeGreaterThan(0);
    const embeddedCapture = inspector.getByRole('button', {name: 'Toggle screencast'});
    if (await embeddedCapture.count() && await embeddedCapture.getAttribute('aria-pressed') === 'true') await embeddedCapture.click();
    await checkElements(inspector, page);
    await selectTab(inspector, tab, 'Console');
    await consoleValue(viewer, inspector, 'Policy destination', 'first');
    await checkPanels(viewer, inspector, tab, fixture);
    await selectTab(inspector, tab, 'Console');
    const captureDigest = async () => digestOf(await image.getAttribute('src') ?? '');
    const before = await captureDigest();
    const secondLog = inspector.locator('.console-message-text').filter({hasText: /^synthetic console log: second document$/});
    await expect(secondLog).toHaveCount(0);
    await page.load(inspected + '/next');
    await expect(viewer.getByText('Second policy document', {exact: true})).toBeVisible();
    await expect(secondLog.last()).toBeVisible();
    await expect.poll(captureDigest).not.toBe(before);
    await consoleValue(viewer, inspector, 'Second policy document', 'second');

    const newFrame = viewer.waitForEvent('framenavigated', frame => frame.url().includes('&restart='));
    const newSocket = viewer.waitForEvent('websocket', ws => ws.url() === websocket);
    await viewer.getByRole('button', {name: 'Reconnect'}).click();
    await Promise.all([newFrame, newSocket]);
    await expect(inspector.getByRole('tabpanel', {name: 'Console panel'})).toBeAttached();
    await consoleValue(viewer, inspector, 'Second policy document', 'reconnected');
    const sequence = Number(await image.getAttribute('data-sequence'));
    assert(Number.isSafeInteger(sequence) && sequence > 0);
    await expect.poll(() => image.evaluate((img, baseline) => Number(img.dataset.sequence) > baseline.sequence &&
      img.dataset.target === baseline.target && img.naturalWidth > 0, {sequence, target: pipe.primary})).toBe(true);
    await expect(viewer.getByText('Second policy document', {exact: true})).toBeVisible();
    pipe.checkPage();
    console.log(`PASS hosted upstream M150 inspector reconnect, second-document Console and newer decoded capture on the original CEF page; viewer Chromium ${browser.version()}`);
  } finally {
    await context.close();
  }
}

async function consoleValue(viewer, inspector, expected, marker) {
  await inspector.locator('#console-prompt [contenteditable=true]').click();
  await viewer.keyboard.insertText(`document.querySelector("#sample").textContent + " (${marker})"`);
  await viewer.keyboard.press('Enter');
  await expect(inspector.getByText(`${expected} (${marker})`, {exact: false}).last()).toBeVisible();
}

async function selectTab(inspector, tab, label) {
  if (await tab(label).isVisible()) await tab(label).click();
  else {
    await inspector.getByRole('button', {name: 'More tabs', exact: true}).first().click();
    await inspector.getByRole('menuitem', {name: label, exact: true}).click();
  }
}

async function checkElements(inspector, page) {
  const sample = inspector.getByRole('treeitem', {name: /Policy destination/});
  await sample.click();
  const color = inspector.locator('.webkit-css-property').filter({hasText: /^color$/}).first();
  await expect(color).toBeVisible();
  await color.locator('..').locator('.value').click();
  await inspector.getByRole('textbox', {name: 'R in RGBA'}).fill('70');
  await inspector.getByRole('textbox', {name: 'G in RGBA'}).fill('90');
  await inspector.getByRole('textbox', {name: 'B in RGBA'}).fill('110');
  await sample.click();
  await expect.poll(() => page.evaluate('getComputedStyle(document.querySelector("#sample")).color')).toBe('rgb(70, 90, 110)');
  console.log('PASS hosted Elements edited the inspected element CSS');
}

async function checkPanels(viewer, inspector, tab, {page, inspected, observed}) {
  await selectTab(inspector, tab, 'Network');
  assert.equal(await page.evaluate("window.requestFixture(); 'started'"), 'started');
  await inspector.getByText('response', {exact: true}).first().click();
  await inspector.getByRole('tab', {name: 'Response', exact: true}).click();
  await expect(inspector.getByText('synthetic-network-response', {exact: true})).toBeVisible();
  console.log('PASS hosted Network inspected the synthetic response body');

  await selectTab(inspector, tab, 'Sources');
  await viewer.keyboard.press('ControlOrMeta+p');
  await inspector.getByRole('option', {name: /^target\.js /}).click();
  const line = inspector.locator('.cm-lineNumbers .cm-gutterElement').getByText('7', {exact: true});
  await line.click();
  await page.evaluate("setTimeout(window.runFixture, 50); 'scheduled'");
  const resume = inspector.getByRole('button', {name: /^Resume script execution/}).first();
  await expect(resume).toBeVisible();
  await resume.click();
  await expect.poll(() => page.evaluate("document.querySelector('#sample').dataset.breakpoint")).toBe('synthetic-source-breakpoint');
  console.log('PASS hosted Sources breakpoint paused and resumed live JavaScript');

  await selectTab(inspector, tab, 'Application');
  const local = inspector.getByRole('treeitem', {name: 'Local storage', exact: true});
  await local.click();
  await local.press('ArrowRight');
  await inspector.getByRole('treeitem', {name: /127\.0\.0\.1/}).first().click();
  await expect(inspector.getByRole('cell', {name: 'synthetic-storage-value', exact: true})).toBeVisible();
  assert.equal(await page.evaluate("fetch('/cookie-check', {cache:'no-store'}).then(r => r.status)"), 204);
  const {cookies} = await page.command('Network.getCookies', {urls: [inspected + '/']});
  assert(cookies.some(cookie => cookie.name === 'probeCookie' && cookie.value === 'synthetic-cookie-value' &&
    cookie.httpOnly && cookie.sameSite === 'Strict'));
  const cookieTree = inspector.getByRole('treeitem', {name: 'Cookies', exact: true});
  await cookieTree.click();
  await cookieTree.press('ArrowRight');
  await inspector.getByRole('treeitem', {name: /127\.0\.0\.1/}).last().click();
  await expect(inspector.getByRole('cell', {name: 'synthetic-cookie-value', exact: true})).toBeVisible();
  console.log('PASS hosted Application showed local storage and the corroborated HttpOnly cookie');

  const device = inspector.getByRole('button', {name: /^Toggle device toolbar/});
  const initialWidth = await page.evaluate('innerWidth');
  await device.click();
  const width = inspector.getByRole('spinbutton', {name: 'Width', exact: true});
  await width.fill('375');
  await width.press('Tab');
  await expect.poll(() => page.evaluate('innerWidth')).toBe(375);
  await device.click();
  await expect.poll(() => page.evaluate('innerWidth')).toBe(initialWidth);
  console.log('PASS hosted Emulation changed the viewport to 375 and restored it');

  assert.equal(await page.evaluate("document.querySelector('iframe').contentDocument.body.textContent"), 'Synthetic owned iframe');
  await page.evaluate("window.startFixtureWorker(); 'started'");
  await expect.poll(() => observed.has('worker-attached')).toBe(true);
  await expect.poll(() => page.evaluate("document.querySelector('#sample').dataset.worker")).toBe('synthetic-worker-result');
  console.log('PASS hosted inspector observed the owned iframe and dedicated worker');
}
