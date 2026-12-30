import assert from 'node:assert/strict';
import {spawn} from 'node:child_process';
import {once} from 'node:events';
import {access, mkdir, writeFile} from 'node:fs/promises';
import {join} from 'node:path';
import {createInterface} from 'node:readline';
import {setTimeout as delay} from 'node:timers/promises';
import {fileURLToPath} from 'node:url';
import {checkDownloadFiles, checkDownloads, checkFiles, checkProxy, checkProxyDown, control} from './checks.mjs';
import {checkHosted} from './hosted.mjs';
import {checkLinuxRuntime, startPipe} from './pipe.mjs';

async function startFixtures(scratch) {
  const path = fileURLToPath(new URL('./fixtures.py', import.meta.url));
  const child = spawn(process.env.CEF_POLICY_PYTHON, ['-B', path, scratch], {stdio: ['pipe', 'pipe', 'inherit']});
  const stdout = createInterface({input: child.stdout});
  const lines = stdout[Symbol.asyncIterator]();
  const closed = once(child, 'close');
  child.stdin.on('error', () => {});
  const read = async () => {
    const {value, done} = await Promise.race([
      lines.next(), delay(7000, {done: true}, {ref: false}),
    ]);
    assert(!done, 'Fixture process failed to reply');
    return JSON.parse(value);
  };
  const send = async command => {
    child.stdin.write(command + '\n');
    return read();
  };
  const close = async () => {
    child.stdin.end();
    const exit = await Promise.race([closed, delay(3000, null, {ref: false})]);
    if (!exit) {
      child.kill('SIGTERM');
      await closed;
      throw new Error('Fixture process did not exit after stdin closure');
    }
    assert.deepEqual(exit, [0, null]);
  };
  try {
    const addresses = await read();
    return {...addresses, snapshot: () => send('snapshot'), drop: () => send('drop'), close};
  } catch (error) {
    await close().catch(() => {});
    throw error;
  }
}

async function run(executable, bundle, archiveSha, source, scratch) {
  await mkdir(join(scratch, 'files'), {mode: 0o700});
  const invented = join(scratch, 'files', 'synthetic-upload.txt');
  await writeFile(invented, 'only the test harness owns this synthetic file\n', {mode: 0o600});
  const fixtures = await startFixtures(scratch);
  const fail = [];
  const check = async (description, fn) => {
    try {
      await fn();
    } catch (error) {
      console.error(`FAIL ${description}: ${error.stack ?? error}`);
      fail.push(description);
    }
  };

  try {
    const origin = `http://127.0.0.1:${fixtures.origin}`;
    const pipe = await startPipe(executable, join(scratch, 'b'), fixtures);
    try {
      const {sessionId} = await pipe.command('Target.attachToTarget', {targetId: pipe.primary, flatten: true});
      const page = control(pipe, sessionId);
      await page.command('Page.enable');
      await check('authenticated proxy and strict TLS', () => checkProxy(page, pipe, fixtures, fixtures.snapshot));
      await page.load(origin + '/');
      await check('native sandbox and absence of CEF IP listeners', async () => {
        await checkLinuxRuntime(pipe, fixtures, page, origin + '/');
        console.log('PASS only owned decoy and relay TCP listeners in the browser namespace');
      });
      await check('file and directory picker policy', () => checkFiles(page, pipe));
      await check('download policy', () => checkDownloads(page, pipe, fixtures.snapshot, origin, scratch));
      await check('matched hosted inspector', async () => {
        await page.load(origin + '/');
        await checkHosted({archiveSha, bundle, source, inspected: origin, page, pipe});
        await checkLinuxRuntime(pipe, fixtures, page, origin + '/next');
      });
      await check('forced proxy outage', () => checkProxyDown(page, fixtures, fixtures.drop, scratch));
      pipe.checkPage();
    } finally {
      await pipe.close();
      pipe.assertClosed();
    }
    await checkDownloadFiles(scratch);
    await access(invented);
  } finally {
    await fixtures.close();
  }
  assert.deepEqual(fail, [], 'Failed native CEF policy checks');
  console.log('PASS one CEF page and one native browser lifetime for policy plus hosted frontend');
}

await run(...process.argv.slice(2));
