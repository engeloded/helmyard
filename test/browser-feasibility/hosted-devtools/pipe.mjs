import assert from 'node:assert/strict';
import {spawn} from 'node:child_process';
import {EventEmitter} from 'node:events';
import {mkdir, readFile, readdir, readlink} from 'node:fs/promises';
import {join} from 'node:path';
import {setTimeout as delay} from 'node:timers/promises';

const engine = '320e043c27115e490236803d38a3bac84239eff5';
const product = 'Chrome/159.0.8154.112';

export async function startPipe(executable, profile) {
  await mkdir(profile, {mode: 0o700});
  const child = spawn(executable, [
    '--headless', '--remote-debugging-pipe', `--user-data-dir=${profile}`, '--no-first-run',
    '--no-default-browser-check', '--disable-background-networking', '--use-mock-keychain',
    '--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1', 'about:blank',
  ], {stdio: ['ignore', 'ignore', 'pipe', 'pipe', 'pipe'], env: {HOME: profile, TMPDIR: process.env.TMPDIR ?? profile, PATH: '/usr/bin:/bin'}});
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
    child.stdio[3].end();
    for (const signal of ['SIGTERM', 'SIGKILL']) {
      if (await Promise.race([closed, delay(1500, false, {ref: false})])) return;
      if (child.pid && child.exitCode === null && child.signalCode === null) child.kill(signal);
    }
    if (!await Promise.race([closed, delay(1500, false, {ref: false})])) {
      throw new Error('Owned Chromium did not close after termination');
    }
  }

  try {
    const version = await command('Browser.getVersion');
    assert.equal(version.product, product);
    assert.equal(version.revision, `@${engine}`);
    console.log(`Inspected runtime ${version.product}, engine ${version.revision}`);
    const {targetInfos} = await command('Target.getTargets');
    const [primary, ...extras] = targetInfos.filter(info => info.type === 'page');
    assert(primary && extras.length === 0, 'Expected one owned page at startup');
    return {call, command, close, events, primary: primary.targetId, child};
  } catch (error) {
    await close().catch(() => {});
    throw new Error(`${error.message}\n${diagnostics}`, {cause: error});
  }
}

export async function checkLinuxRuntime(pipe) {
  if (process.platform !== 'linux') return;
  const {processInfo} = await pipe.command('SystemInfo.getProcessInfo');
  const renderers = processInfo.filter(({type}) => type === 'renderer');
  assert(renderers.length > 0);
  for (const {id} of renderers) {
    const status = await readFile(`/proc/${id}/status`, 'utf8');
    assert.match(status, /^NoNewPrivs:\s+1$/m);
    assert.match(status, /^Seccomp:\s+2$/m);
  }
  const listeners = new Set();
  for (const protocol of ['tcp', 'tcp6', 'udp', 'udp6']) {
    const table = await readFile(`/proc/net/${protocol}`, 'utf8');
    for (const row of table.trim().split('\n').slice(1)) {
      const fields = row.trim().split(/\s+/);
      if (fields[3] === '0A' || protocol.startsWith('udp') && fields[3] === '07') listeners.add(fields[9]);
    }
  }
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
