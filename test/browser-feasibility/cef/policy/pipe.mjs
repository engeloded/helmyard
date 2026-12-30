import assert from 'node:assert/strict';
import {spawn} from 'node:child_process';
import {randomUUID} from 'node:crypto';
import {EventEmitter} from 'node:events';
import {mkdir, readFile, readdir, readlink} from 'node:fs/promises';
import {join} from 'node:path';
import {fileURLToPath} from 'node:url';
import {setTimeout as delay} from 'node:timers/promises';

const engine = 'f9bafaff6cd140ac12949071a417ed464f9808c5';
const product = 'Chrome/150.0.7871.323';

export async function startPipe(executable, profile, fixture) {
  await mkdir(profile, {mode: 0o700});
  const home = join(profile, 'home');
  const runtime = join(profile, 'xdg-runtime');
  await Promise.all([mkdir(home, {mode: 0o700}), mkdir(runtime, {mode: 0o700}),
    ...['tmp', 'cache', 'data', 'config'].map(name => mkdir(join(profile, name), {mode: 0o700}))]);
  const namespace = await readlink('/proc/self/ns/net');
  let createCount = 0;
  let startupLine;
  const lines = [];
  const browserArgs = [
    '--headless', '--disable-gpu', '--remote-debugging-pipe', '--no-first-run',
    '--no-default-browser-check', '--disable-background-networking',
    '--disable-component-update', '--disable-sync', '--disable-quic', '--disable-chrome-login-prompt',
    `--proxy-server=http://127.0.0.1:${fixture.proxy}`, '--proxy-bypass-list=<-loopback>',
    '--force-webrtc-ip-handling-policy=disable_non_proxied_udp',
    '--disable-blink-features=FileSystemAccessLocal', '--password-store=basic',
    '--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1',
  ];
  const relay = fileURLToPath(new URL('./relay.py', import.meta.url));
  const child = spawn('/usr/bin/unshare', [
    '--net', process.env.CEF_POLICY_PYTHON, '-B', relay, fixture.channel, String(fixture.proxy), namespace,
    [fixture.origin, fixture.denied, fixture.tls].join(','), executable, ...browserArgs,
  ], {cwd: profile, stdio: ['pipe', 'pipe', 'pipe', 'pipe', 'pipe'],
    env: {
      HOME: home, CEF_PROBE_PROFILE: profile, CEF_POLICY_PROXY_AUTH_FILE: fixture.config,
      TMPDIR: join(profile, 'tmp'), XDG_RUNTIME_DIR: runtime,
      XDG_CONFIG_HOME: join(profile, 'config'), XDG_CACHE_HOME: join(profile, 'cache'),
      XDG_DATA_HOME: join(profile, 'data'), PATH: '/usr/bin:/bin', LANG: 'C.UTF-8',
      DBUS_SYSTEM_BUS_ADDRESS: `unix:path=${join(runtime, 'no-system-bus')}`,
      DBUS_SESSION_BUS_ADDRESS: `unix:path=${join(runtime, 'no-session-bus')}`,
    }});
  let stdout = '';
  child.stdout.setEncoding('utf8');
  child.stdout.on('data', chunk => {
    stdout += chunk;
    let newline;
    while ((newline = stdout.indexOf('\n')) !== -1) {
      const line = stdout.slice(0, newline);
      stdout = stdout.slice(newline + 1);
      if (line.startsWith('CREATE ')) {
        createCount++;
        startupLine ??= line;
      }
      lines.push(line);
      console.log('CEF helper:', line);
    }
  });
  child.stdin.on('error', () => {});
  const closed = new Promise(resolve => child.once('close', () => resolve(true)));
  const events = new EventEmitter();
  const pending = new Map();
  let lastId = 0;
  let buffer = Buffer.alloc(0);
  let diagnostics = '';
  let stopped;
  child.stderr.on('data', data => { diagnostics = (diagnostics + data).slice(-3000); });
  const stop = error => {
    stopped ??= error;
    for (const {reject} of pending.values()) reject(stopped);
  };
  child.on('error', stop);
  child.stderr.on('error', error => { diagnostics += ` stderr: ${error.code}`; });
  child.on('exit', () => stop(new Error(`Owned Chromium exited. ${diagnostics}`)));
  child.stdio[3].on('error', stop);
  child.stdio[4].on('error', stop);
  child.stdio[4].on('data', data => {
    buffer = Buffer.concat([buffer, data]);
    if (buffer.length > 16 * 1024 * 1024) {
      stop(new Error('Oversized private pipe reply'));
      child.kill();
      return;
    }
    let end;
    while ((end = buffer.indexOf(0)) !== -1) {
      const wire = buffer.subarray(0, end);
      buffer = buffer.subarray(end + 1);
      const message = JSON.parse(wire);
      if (message.id === undefined) events.emit('protocol', message);
      else pending.get(message.id)?.resolve(message);
    }
  });

  async function call(method, params = {}, sessionId) {
    if (stopped) throw stopped;
    assert(pending.size < 256, 'Private pipe request limit');
    const id = ++lastId;
    let timer;
    try {
      return await new Promise((resolve, reject) => {
        pending.set(id, {resolve, reject});
        timer = setTimeout(() => reject(new Error(`Pipe timeout in ${method}`)), 8000);
        child.stdio[3].write(JSON.stringify({id, method, params, sessionId}) + '\0');
      });
    } finally {
      clearTimeout(timer);
      pending.delete(id);
    }
  }

  async function command(method, params, sessionId) {
    const {result, error} = await call(method, params, sessionId);
    if (error) throw new Error(`${method}: ${error.message}`);
    return result;
  }

  async function close() {
    if (child.exitCode === null && child.signalCode === null) child.stdin.end('close\n');
    try {
      for (const signal of ['SIGTERM', 'SIGKILL']) {
        if (await Promise.race([closed, delay(1500, false, {ref: false})])) return;
        if (child.pid && child.exitCode === null && child.signalCode === null) child.kill(signal);
      }
      if (!await Promise.race([closed, delay(1500, false, {ref: false})])) {
        throw new Error('Owned Chromium did not close after termination');
      }
    } finally {
      child.stdio[3].end();
    }
  }

  try {
    const version = await command('Browser.getVersion');
    assert.equal(version.product, product);
    assert.equal(version.revision, `@${engine}`);
    console.log(`Inspected runtime ${version.product}, engine ${version.revision}`);
    const observedPages = new Set();
    events.on('protocol', ({method, params}) => {
      if (method === 'Target.targetCreated' && params.targetInfo.type === 'page') {
        observedPages.add(params.targetInfo.targetId);
      }
    });
    await command('Target.setDiscoverTargets', {discover: true});
    let pages;
    for (let attempt = 0; attempt < 50; attempt++) {
      const {targetInfos} = await command('Target.getTargets');
      pages = targetInfos.filter(info => info.type === 'page');
      if (pages.length && startupLine) break;
      await delay(40);
    }
    const [primary, ...extras] = pages;
    assert(primary && extras.length === 0, 'Expected one owned page at startup');
    assert.equal(startupLine, 'CREATE 1 1 0 1 2 0');
    observedPages.add(primary.targetId);
    const checkPage = () => {
      assert.equal(createCount, 1, 'Unexpected additional CEF browser');
      assert.deepEqual([...observedPages], [primary.targetId]);
    };
    const native = line => child.stdin.write(line + '\n');
    const assertClosed = () => {
      assert.equal(child.exitCode, 0, diagnostics);
      assert.equal(lines.filter(line => line === 'CLOSE 1').length, 1);
    };
    return {call, command, close, events, primary: primary.targetId, child, checkPage,
      native, lines, assertClosed, namespace};
  } catch (error) {
    await close().catch(() => {});
    throw new Error(`${error.message}\n${diagnostics}`, {cause: error});
  }
}

async function committedRenderer(pipe, page, url) {
  const marker = `cef-policy-${randomUUID()}`;
  const trace = await new Promise((resolve, reject) => {
    const timer = setTimeout(() => finish(new Error('Timed out waiting for renderer sandbox trace')), 6000);
    const listener = message => {
      if (message.method === 'Tracing.tracingComplete') finish(null, message.params);
    };
    function finish(error, params) {
      clearTimeout(timer);
      pipe.events.off('protocol', listener);
      if (error) reject(error);
      else resolve(params);
    }
    pipe.events.on('protocol', listener);
    void (async () => {
      await pipe.command('Tracing.start', {transferMode: 'ReturnAsStream',
        traceConfig: {includedCategories: ['devtools.timeline']}});
      try {
        assert.equal(await page.evaluate(`(() => {
          if (window !== window.top || location.href !== ${JSON.stringify(url)}) return false;
          console.timeStamp(${JSON.stringify(marker)});
          return true;
        })()`), true, 'Sandbox marker must run in the intended committed document');
      } finally {
        await pipe.command('Tracing.end');
      }
    })().catch(finish);
  });
  assert.equal(trace.dataLossOccurred, false);
  const chunks = [];
  try {
    for (let index = 0; index < 16; index++) {
      const part = await pipe.command('IO.read', {handle: trace.stream, size: 65536});
      chunks.push(Buffer.from(part.data, part.base64Encoded ? 'base64' : 'utf8'));
      if (!part.eof) continue;
      const parsed = JSON.parse(Buffer.concat(chunks).toString('utf8'));
      const matches = parsed.traceEvents.filter(event => event.name === 'TimeStamp' && event.args?.data?.name === marker);
      assert.equal(matches.length, 1, 'Expected one trace marker from the committed page');
      return matches[0].pid;
    }
    throw new Error('The sandbox attribution trace exceeded 1 MiB');
  } finally {
    await pipe.command('IO.close', {handle: trace.stream});
  }
}

async function securityStatus(pid) {
  const status = await readFile(`/proc/${pid}/status`, 'utf8');
  return Object.fromEntries([...status.matchAll(/^(NoNewPrivs|Seccomp|Seccomp_filters):\s+(\d+)$/gm)]
    .map(([, name, value]) => [name, Number(value)]));
}

export async function checkLinuxRuntime(pipe, fixture, page, url) {
  const renderer = await committedRenderer(pipe, page, url);
  const browserNet = await readlink(`/proc/${pipe.child.pid}/ns/net`);
  assert.notEqual(browserNet, pipe.namespace);
  const {processInfo} = await pipe.command('SystemInfo.getProcessInfo');
  assert.equal(processInfo.find(({id}) => id === pipe.child.pid)?.type, 'browser');
  assert.equal(processInfo.find(({id}) => id === renderer)?.type, 'renderer');
  const browserStatus = await securityStatus(pipe.child.pid);
  const rendererStatus = await securityStatus(renderer);
  assert.equal(rendererStatus.NoNewPrivs, 1);
  assert.equal(rendererStatus.Seccomp, 2);
  assert(rendererStatus.Seccomp_filters > browserStatus.Seccomp_filters);
  for (const namespace of ['net', 'pid', 'user']) {
    assert.notEqual(await readlink(`/proc/${renderer}/ns/${namespace}`),
      await readlink(`/proc/${pipe.child.pid}/ns/${namespace}`));
  }
  console.log(`PASS committed ${new URL(url).pathname} renderer seccomp and namespaces`, {browserStatus, rendererStatus});
  const listeners = new Set();
  const endpoints = [];
  for (const protocol of ['tcp', 'tcp6', 'udp', 'udp6']) {
    const table = await readFile(`/proc/${pipe.child.pid}/net/${protocol}`, 'utf8');
    for (const row of table.trim().split('\n').slice(1)) {
      const fields = row.trim().split(/\s+/);
      if (fields[3] === '0A' || protocol.startsWith('udp') && fields[3] === '07') {
        listeners.add(fields[9]);
        if (protocol.startsWith('tcp')) endpoints.push(`${protocol}:${fields[1]}`);
      }
    }
  }
  const expected = [fixture.origin, fixture.proxy].map(port =>
    `tcp:0100007F:${port.toString(16).toUpperCase().padStart(4, '0')}`);
  assert.deepEqual(endpoints.sort(), expected.sort(), 'Browser namespace TCP listeners');
  for (const id of new Set([pipe.child.pid, ...processInfo.map(process => process.id)])) {
    const descriptors = `/proc/${id}/fd`;
    for (const fd of await readdir(descriptors)) {
      const link = await readlink(join(descriptors, fd)).catch(error => {
        if (error.code !== 'ENOENT') throw error;
        return '';
      });
      const socket = /^socket:\[(\d+)\]$/.exec(link);
      if (socket && listeners.has(socket[1])) throw new Error('Unexpected Chromium IP listener');
    }
  }
}
