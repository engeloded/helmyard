import assert from 'node:assert/strict';
import {readFile, readdir} from 'node:fs/promises';
import {setTimeout as delay} from 'node:timers/promises';

export async function until(read, predicate = Boolean, description = 'fixture condition') {
  const deadline = performance.now() + 6000;
  let value;
  while (performance.now() < deadline) {
    value = await read();
    if (predicate(value)) return value;
    await delay(40);
  }
  assert.fail(`Timed out waiting for ${description}: ${JSON.stringify(value)}`);
}

export function control(pipe, session) {
  const command = (method, params = {}) => pipe.command(method, params, session);
  const evaluate = async expression => {
    const {result, exceptionDetails} = await command('Runtime.evaluate',
      {expression, returnByValue: true, awaitPromise: true});
    assert.equal(exceptionDetails, undefined);
    return result.value;
  };
  const navigate = url => command('Page.navigate', {url});
  const load = async (url, native = false) => {
    if (native) pipe.native('load ' + url);
    else {
      const result = await navigate(url);
      assert.equal(result.errorText, undefined);
    }
    await until(async () => {
      try {
        return await evaluate(`location.href === ${JSON.stringify(url)} && document.readyState === 'complete'`);
      } catch (error) {
        if (!/context|navigat/i.test(error.message)) throw error;
        return false;
      }
    }, Boolean, 'fixture document commit');
  };
  const click = async selector => {
    const [x, y] = await evaluate(`(() => {
      const r = document.querySelector(${JSON.stringify(selector)}).getBoundingClientRect();
      return [Math.floor(r.x + r.width/2), Math.floor(r.y + r.height/2)];
    })()`);
    pipe.native(`click ${x} ${y}`);
  };
  return {command, evaluate, navigate, load, click};
}

export async function checkProxy(page, pipe, fixture, snapshot) {
  const real = `http://127.0.0.1:${fixture.origin}`;
  const second = `http://localhost:${fixture.origin}`;
  await page.load(real + '/', true);
  await page.load(second + '/next');
  assert.equal(await page.evaluate('document.title'), 'Second policy document');
  await page.load(real + '/');
  const cookie = await page.evaluate("fetch('/cookie-check', {cache:'no-store'}).then(r => r.status)");
  assert.equal(cookie, 204);
  assert.deepEqual(await page.evaluate(`new Promise(resolve => {
    const socket = new WebSocket('ws://' + location.host + '/hmr');
    const timeout = setTimeout(() => { socket.close(); resolve('timeout'); }, 3500);
    socket.onmessage = event => { clearTimeout(timeout); socket.close(); resolve(event.data); };
    socket.onerror = () => { clearTimeout(timeout); resolve('error'); };
  }).then(value => JSON.parse(value))`), {type: 'update'});
  await until(() => pipe.lines.includes('POLICY AUTH'), Boolean, 'native proxy-auth callback');
  const state = await snapshot();
  assert(state.challenges >= 2, 'Expected explicit unauthenticated control and Chromium challenge');
  for (const name of ['/live-origin-control', '/live-denied-control']) assert.equal(state.hits[name], 1);
  assert.equal(state.hits['/no-auth'] ?? 0, 0);
  for (const path of ['/', '/next', '/cookie-check']) {
    assert(state.hits[path] > 0 && state.hits[path] === state.forwarded.filter(value => value === path).length, path);
  }
  assert(state.tunneled.includes(`127.0.0.1:${fixture.origin}`) && state.hits['/hmr'] === 1);
  console.log('PASS authenticated proxy forwarded both loopback origins, the HttpOnly cookie and the fixture WebSocket update');

  const denied = await page.navigate(`http://127.0.0.1:${fixture.denied}/denied-test`);
  assert(denied.errorText || await page.evaluate('document.title') !== 'Policy destination');
  const tls = await page.navigate(`https://127.0.0.1:${fixture.tls}/untrusted-tls`);
  assert.equal(tls.errorText, 'net::ERR_CERT_AUTHORITY_INVALID');
  const failures = await snapshot();
  assert(failures.denied.includes('/denied-test'));
  assert(failures.tunneled.includes(`127.0.0.1:${fixture.tls}`));
  for (const path of ['/denied-test', '/untrusted-tls']) assert.equal(failures.hits[path] ?? 0, 0);
  console.log('PASS denied authority reached proxy only and strict certificate rejection preceded origin HTTP');
}

export async function checkFiles(page, pipe) {
  assert.equal(await page.evaluate('isSecureContext'), true);
  for (const [id, mode] of [['legacy', 0], ['directory', 2]]) {
    const lines = pipe.lines.length;
    await page.click('#' + id);
    await until(() => pipe.lines.slice(lines).includes(`POLICY CHOOSER ${mode}`), Boolean, `native ${id} callback`);
    await until(() => page.evaluate(`Boolean(results.${id}Trusted && results.${id}Canceled
      && document.getElementById('${id}').files.length === 0)`), Boolean, `${id} trusted cancellation`);
    console.log(`PASS trusted ${id} input reached CEF native chooser mode ${mode} and returned no files`);
  }
  for (const name of ['showOpenFilePicker', 'showSaveFilePicker', 'showDirectoryPicker']) {
    assert.equal(await page.evaluate(`typeof window.${name}`), 'undefined');
    assert.equal(await page.evaluate(`results.apiTrusted = false; pick('${name}'); 'armed'`), 'armed');
    await page.click('#api');
    await until(() => page.evaluate(`results.apiTrusted && results.${name}`), value => value === 'TypeError', name);
    console.log(`PASS trusted secure-context ${name} attempt could not obtain a handle (API disabled)`);
  }
}

export async function checkDownloads(page, pipe, snapshot, origin, scratch) {
  for (const id of ['download', 'blob-download']) {
    const lines = pipe.lines.length;
    await page.click('#' + id);
    await until(() => page.evaluate(`results['${id}Trusted']`), value => value === true, id + ' trusted activation');
    const marker = await until(() => pipe.lines.slice(lines).find(line => /^POLICY DOWNLOAD (veto|before|cancel)$/.test(line)),
      Boolean, id + ' native veto');
    console.log(`PASS trusted ${id} reached ${marker}`);
  }
  const lines = pipe.lines.length;
  const attachment = await page.navigate(origin + '/download?browser');
  assert(attachment.errorText === 'net::ERR_ABORTED' || attachment.isDownload, 'Missing attachment behavior');
  const marker = await until(() => pipe.lines.slice(lines).find(line => /^POLICY DOWNLOAD (veto|before|cancel)$/.test(line)),
    Boolean, 'browser attachment native download guard');
  const state = await snapshot();
  assert(state.forwarded.includes('/download?browser') && state.hits['/download?browser'] === 1);
  assert((await page.evaluate('document.querySelector("#sample")?.textContent'))?.includes('Policy destination'));
  await checkDownloadFiles(scratch);
  console.log(`PASS authenticated browser attachment reached ${marker}, kept the page and wrote no named download`);
}

export async function checkDownloadFiles(scratch) {
  const files = await readdir(scratch, {recursive: true});
  assert(!files.some(file => /(?:helmyard-fixture\.txt|cef-policy-blob\.txt|\.crdownload)/.test(file)),
    'A synthetic download appeared under private scratch');
}

export async function checkProxyDown(page, fixture, drop, scratch) {
  const decoy = scratch + '/decoy-hits';
  assert.equal(await readFile(decoy, 'utf8'), 'hit\n');
  assert.deepEqual(await drop(), {dropped: true});
  const result = await page.navigate(`http://127.0.0.1:${fixture.origin}/proxy-down`);
  assert.match(result.errorText, /^net::ERR_(PROXY_CONNECTION_FAILED|CONNECTION_CLOSED|EMPTY_RESPONSE|TUNNEL_CONNECTION_FAILED)$/);
  assert.equal(await readFile(decoy, 'utf8'), 'hit\n');
  console.log(`PASS stopped proxy produced ${result.errorText}; reachable direct loopback decoy received only its positive control`);
}
