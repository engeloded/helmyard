import assert from 'node:assert/strict';
import {EventEmitter} from 'node:events';
import test from 'node:test';
import {bridge} from './bridge.mjs';
import {ownsFrame, targetState, trackEvent} from './authority.mjs';

const frame = {id: 'page-frame', loaderId: 'page-document', url: 'http://127.0.0.1/'};

function fixture(getFrameTree) {
  const socket = Object.assign(new EventEmitter(), {
    terminate() { this.emit('close'); },
  });
  const detaches = [];
  const pipe = {
    primary: 'page-target',
    events: new EventEmitter(),
    async command(method, params) {
      if (method === 'Target.attachToTarget') return {sessionId: 'page-session'};
      if (method === 'Page.enable') return {};
      if (method === 'Target.detachFromTarget') return this.call(method, params);
      assert.equal(method, 'Page.getFrameTree');
      return getFrameTree(socket);
    },
    async call(method, {sessionId}) {
      assert.equal(method, 'Target.detachFromTarget');
      detaches.push(sessionId);
      return {result: {}};
    },
  };
  return {socket, pipe, detaches};
}

async function start({pipe, socket}) {
  await bridge(pipe, socket, 'http://127.0.0.1', () => true, null, () => {});
}

test('frame-tree failure releases the partially initialized session', async () => {
  const f = fixture(() => { throw new Error('Synthetic frame-tree failure'); });
  await start(f);
  assert.deepEqual(f.detaches, ['page-session']);
  assert.equal(f.pipe.events.listenerCount('protocol'), 0);
});

test('disconnect during frame-tree initialization releases the session once', async () => {
  const f = fixture(socket => {
    socket.terminate();
    return {frameTree: {frame}};
  });
  await start(f);
  assert.deepEqual(f.detaches, ['page-session']);
  assert.equal(f.pipe.events.listenerCount('protocol'), 0);
});

test('disconnect after setup releases the session and its event subscription', async () => {
  const f = fixture(() => ({frameTree: {frame}}));
  await start(f);
  assert.equal(f.pipe.events.listenerCount('protocol'), 1);
  f.socket.terminate();
  assert.deepEqual(f.detaches, ['page-session']);
  assert.equal(f.pipe.events.listenerCount('protocol'), 0);
});

test('console eval forwards the owned context and fixture evaluation flags', async () => {
  const f = fixture(() => ({frameTree: {frame}}));
  const detached = f.pipe.call;
  const executed = [];
  f.pipe.call = async (method, params, sessionId) => {
    if (method === 'Target.detachFromTarget') return detached(method, params);
    executed.push({method, params, sessionId});
    return {result: {}};
  };
  f.socket.OPEN = f.socket.readyState = 1;
  f.socket.send = wire => f.socket.emit('reply', JSON.parse(wire));
  await start(f);
  const protocol = (method, params) => f.pipe.events.emit('protocol', {method, params, sessionId: 'page-session'});
  protocol('Runtime.executionContextCreated', {
    context: {id: 8, uniqueId: 'known', origin: 'http://127.0.0.1', auxData: {isDefault: true, frameId: frame.id}},
  });
  const reply = new Promise(resolve => f.socket.once('reply', resolve));
  f.socket.emit('message', JSON.stringify({id: 1, method: 'Runtime.evaluate', params: {
    expression: '2 + 2', contextId: 8, userGesture: true, allowUnsafeEvalBlockedByCSP: true,
    includeCommandLineAPI: true, disableBreaks: true,
  }}), false);
  assert.equal((await reply).id, 1);
  const [evaluation] = executed;
  assert.equal(evaluation.method, 'Runtime.evaluate');
  assert.equal(evaluation.sessionId, 'page-session');
  assert.equal(evaluation.params.uniqueContextId, 'known');
  for (const key of ['userGesture', 'allowUnsafeEvalBlockedByCSP', 'includeCommandLineAPI', 'disableBreaks']) {
    assert.equal(evaluation.params[key], false, key);
  }
  f.socket.terminate();
});


test('frame departure retires the child grants and preserves the current root grants', () => {
  const origin = 'http://127.0.0.1';
  const child = {id: 'child', parentId: frame.id, loaderId: 'child-document', url: `${origin}/frame`};
  const target = targetState('page', {frame, childFrames: [{frame: child}]});
  for (const entry of [frame, child]) {
    const event = {method: 'Network.requestWillBeSent', params: {
      frameId: entry.id, loaderId: entry.loaderId, requestId: entry.id, request: {url: entry.url},
    }};
    assert(trackEvent(event, target, origin));
    target.storageKeys.set(entry.id, `${origin}/`);
  }
  trackEvent({method: 'Page.frameDetached', params: {frameId: child.id}}, target, origin);
  assert(!ownsFrame(target, child.id, origin));
  assert(!target.requests.has(child.id));
  assert(!target.storageKeys.has(child.id));
  assert(ownsFrame(target, frame.id, origin));
  assert(target.requests.has(frame.id));
  assert(target.storageKeys.has(frame.id));

  const unrelated = {...frame, loaderId: 'different-document', url: 'https://example.invalid/'};
  trackEvent({method: 'Page.frameNavigated', params: {frame: unrelated}}, target, origin);
  assert(!ownsFrame(target, frame.id, origin));
  assert.equal(target.requests.size, 0);
  assert.equal(target.storageKeys.size, 0);
});
