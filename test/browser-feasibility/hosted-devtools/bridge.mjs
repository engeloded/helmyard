import {ownsFrame, targetState, trackEvent, validOrigin} from './authority.mjs';

// Synthetic target policy for the pinned hosted frontend. The relay has no raw CDP endpoint.
const allowed = new Set(`
  Accessibility.enable Accessibility.disable Accessibility.getPartialAXTree
  CSS.enable CSS.disable CSS.getComputedStyleForNode CSS.getMatchedStylesForNode
  CSS.getInlineStylesForNode CSS.getStyleSheetText CSS.getPlatformFontsForNode
  CSS.getLayersForNode CSS.setStyleTexts CSS.setEffectivePropertyValueForNode
  DOM.enable DOM.disable DOM.getDocument DOM.requestChildNodes DOM.describeNode
  DOM.getOuterHTML DOM.getBoxModel DOM.getNodeForLocation DOM.pushNodesByBackendIdsToFrontend
  DOM.querySelector DOM.querySelectorAll DOM.resolveNode DOM.requestNode DOM.getAttributes
  DOM.getFrameOwner DOM.performSearch DOM.getSearchResults DOM.discardSearchResults
  Debugger.enable Debugger.disable Debugger.setAsyncCallStackDepth Debugger.setPauseOnExceptions
  Debugger.setBreakpointsActive Debugger.setBreakpointByUrl Debugger.setBreakpoint
  Debugger.removeBreakpoint Debugger.getPossibleBreakpoints Debugger.getScriptSource
  Debugger.pause Debugger.resume Debugger.stepInto Debugger.stepOut Debugger.stepOver
  DOMStorage.enable DOMStorage.disable
  Emulation.clearDeviceMetricsOverride
  IndexedDB.enable IndexedDB.disable
  Inspector.enable Inspector.disable
  Log.enable Log.disable Log.clear
  Network.enable Network.disable Network.getRequestPostData
  Overlay.enable Overlay.disable Overlay.hideHighlight Overlay.highlightNode Overlay.setInspectMode
  Page.enable Page.getResourceTree Page.getFrameTree Page.getNavigationHistory
  Performance.enable Performance.disable Performance.getMetrics
  Runtime.enable Runtime.disable Runtime.getProperties Runtime.releaseObject Runtime.releaseObjectGroup
  Runtime.discardConsoleEntries Runtime.runIfWaitingForDebugger
  Security.enable Security.disable
`.trim().split(/\s+/));

const evalFlags = new Set(`
  includeCommandLineAPI silent returnByValue generatePreview userGesture awaitPromise
  throwOnSideEffect disableBreaks replMode allowUnsafeEvalBlockedByCSP
`.trim().split(/\s+/));

function limitedNumber(value, max) {
  return Number.isFinite(value) && value >= 0 && value <= max;
}

function metrics(params) {
  return Object.keys(params).every(key => ['width', 'height', 'deviceScaleFactor', 'mobile', 'scale',
    'screenOrientation', 'screenWidth', 'screenHeight', 'positionX', 'positionY',
    'dontSetVisibleSize', 'viewport', 'devicePosture'].includes(key)) &&
    [params.width, params.height, params.screenWidth ?? 0, params.screenHeight ?? 0,
      params.positionX ?? 0, params.positionY ?? 0].every(value => Number.isInteger(value) && limitedNumber(value, 3000)) &&
    limitedNumber(params.deviceScaleFactor, 5) && limitedNumber(params.scale ?? 1, 5) &&
    typeof params.mobile === 'boolean' &&
    (params.devicePosture === undefined || params.devicePosture?.type === 'continuous') &&
    (params.screenOrientation === undefined || ['portraitPrimary', 'landscapePrimary'].includes(params.screenOrientation?.type) &&
      [0, 90].includes(params.screenOrientation.angle)) &&
    (params.viewport === undefined || ['x', 'y', 'width', 'height', 'scale'].every(key =>
      limitedNumber(params.viewport[key], key === 'scale' ? 5 : 3000)));
}

function evaluation(params, target, callFrame) {
  if (typeof params.expression !== 'string' || params.expression.length > 16384) return null;
  const specific = callFrame ? ['callFrameId', 'scopeNumber'] : ['contextId', 'uniqueContextId'];
  const keys = ['expression', 'objectGroup', 'timeout', ...specific];
  if (!Object.entries(params).every(([key, value]) => evalFlags.has(key) ? typeof value === 'boolean' : keys.includes(key)) ||
      (params.objectGroup !== undefined && (typeof params.objectGroup !== 'string' || params.objectGroup.length > 128)) ||
      (params.timeout !== undefined && (!limitedNumber(params.timeout, 2000) || params.timeout === 0))) return null;
  const {expression, objectGroup, silent, returnByValue, generatePreview, throwOnSideEffect, timeout = 2000} = params;
  const safe = {expression, objectGroup, silent, returnByValue, generatePreview, throwOnSideEffect, timeout,
    includeCommandLineAPI: false};
  if (callFrame) {
    if (!target.callFrames.has(params.callFrameId) ||
        (params.scopeNumber !== undefined && (!Number.isInteger(params.scopeNumber) || !limitedNumber(params.scopeNumber, 64)))) return null;
    return {...safe, throwOnSideEffect: true, callFrameId: params.callFrameId, scopeNumber: params.scopeNumber};
  }
  if (params.contextId !== undefined && params.uniqueContextId !== undefined) return null;
  const context = [...target.contexts].find(([id, known]) => {
    if (params.contextId !== undefined) return id === params.contextId;
    if (params.uniqueContextId !== undefined) return known.uniqueId === params.uniqueContextId;
    return target.kind === 'worker' || known.frameId === target.rootFrame;
  });
  if (!context) return null;
  const [id, {uniqueId}] = context;
  const destination = uniqueId ? {uniqueContextId: uniqueId} : {contextId: id};
  return {...safe, ...destination, awaitPromise: params.awaitPromise, replMode: params.replMode,
    userGesture: false, disableBreaks: false, allowUnsafeEvalBlockedByCSP: false};
}

function restricted(method, params, target, origin) {
  switch (method) {
    case 'Emulation.setDeviceMetricsOverride': return target.kind === 'page' && metrics(params);
    case 'Emulation.clearDeviceMetricsOverride':
    case 'Emulation.resetPageScaleFactor': return target.kind === 'page' && Object.keys(params).length === 0;
    case 'Emulation.setTouchEmulationEnabled': return target.kind === 'page' &&
      typeof params.enabled === 'boolean' && limitedNumber(params.maxTouchPoints ?? 1, 10);
    case 'Emulation.setEmitTouchEventsForMouse': return target.kind === 'page' &&
      typeof params.enabled === 'boolean' && ['mobile', 'desktop', undefined].includes(params.configuration);
    case 'Network.getResponseBody':
    case 'Network.getRequestPostData': return target.requests.has(params.requestId);
    case 'Storage.getStorageKey':
    case 'Storage.getStorageKeyForFrame': return ownsFrame(target, params.frameId, origin) ||
      (method === 'Storage.getStorageKey' && target.kind === 'worker' && params.frameId === undefined);
    case 'DOMStorage.getDOMStorageItems': return params.storageId?.isLocalStorage === true &&
      [...target.storageKeys.values()].includes(params.storageId.storageKey) &&
      (params.storageId.securityOrigin === undefined || params.storageId.securityOrigin === origin);
    case 'Page.getResourceContent': return ownsFrame(target, params.frameId, origin) && validOrigin(params.url, origin);
    case 'Network.getCookies': return Array.isArray(params.urls) && params.urls.length <= 32 &&
      params.urls.length > 0 && params.urls.every(url => validOrigin(url, origin));
    default: return allowed.has(method);
  }
}

export async function bridge(pipe, socket, origin, authorized, reload, trace) {
  let root;
  let attachment;
  let ready = false;
  let closed = false;
  const targets = new Map();
  const clientSessions = new Map();
  const queued = [];
  const inFlight = new Set();
  let nextSession = 0;
  const send = message => {
    if (!authorized() || socket.bufferedAmount > 4 * 1024 * 1024) socket.terminate();
    else if (socket.readyState === socket.OPEN) socket.send(JSON.stringify(message));
  };
  const deny = (request, why = 'Outside fixture inspector policy') => {
    send({id: request.id, sessionId: request.sessionId, error: {code: -32000, message: why}});
  };

  function onProtocol(message) {
    const {method, params, sessionId} = message;
    const target = targets.get(sessionId);
    if (!target || closed) return;
    const wasRootDocument = sessionId === root && method === 'Page.frameNavigated' &&
      params.frame.id === target.rootFrame;
    const generation = target.generation;
    const client = clientSessions.get(sessionId);
    if (method === 'Target.attachedToTarget') {
      // Only a dedicated worker created by the root page. The CDP event must
      // arrive on its private parent session and the fixture owns the script URL.
      if (sessionId !== root || !ownsFrame(target, target.rootFrame, origin) || params.targetInfo.type !== 'worker' ||
          params.targetInfo.url !== `${origin}/worker.js` || params.waitingForDebugger) {
        void pipe.call('Target.detachFromTarget', {sessionId: params.sessionId}).catch(() => {});
        return;
      }
      const alias = `worker-${++nextSession}`;
      targets.set(params.sessionId, targetState('worker'));
      clientSessions.set(params.sessionId, alias);
      trace('worker-attached');
      send({method, params: {...params, sessionId: alias}});
    } else if (method === 'Target.detachedFromTarget') {
      const alias = clientSessions.get(params.sessionId);
      clientSessions.delete(params.sessionId);
      targets.delete(params.sessionId);
      if (alias) send({method, params: {...params, sessionId: alias}, sessionId: client});
    } else if (trackEvent(message, target, origin)) {
      if (wasRootDocument && generation !== target.generation) {
        for (const [sessionId, alias] of clientSessions) {
          clientSessions.delete(sessionId);
          targets.delete(sessionId);
          void pipe.call('Target.detachFromTarget', {sessionId}).catch(() => {});
          send({method: 'Target.detachedFromTarget', params: {sessionId: alias}});
        }
      }
      send({...message, sessionId: client});
    }
  }

  function onMessage(data, binary) {
    if (!authorized()) return socket.terminate();
    if (!ready) {
      if (queued.length >= 64) return socket.terminate();
      queued.push([data, binary]);
      return;
    }
    let request;
    try { request = JSON.parse(data); } catch { return socket.terminate(); }
    if (binary || !Number.isSafeInteger(request?.id) || request.id < 0 || typeof request.method !== 'string' ||
        (request.params !== undefined && (!request.params || typeof request.params !== 'object' || Array.isArray(request.params))) ||
        !Object.keys(request).every(key => ['id', 'method', 'params', 'sessionId'].includes(key))) {
      return socket.terminate();
    }
    const key = JSON.stringify([request.sessionId, request.id]);
    if (inFlight.size >= 128 || inFlight.has(key)) return socket.terminate();
    let session = root;
    if (request.sessionId !== undefined) {
      session = [...clientSessions].find(([, alias]) => alias === request.sessionId)?.[0];
    }
    if (!session || !targets.has(session)) return deny(request);
    inFlight.add(key);
    forward(request, session).catch(() => deny(request, 'Fixture command failed')).finally(() => inFlight.delete(key));
  }

  async function forward(request, session) {
    const {id, method} = request;
    const params = request.params ?? {};
    const target = targets.get(session);
    const reply = result => send({id, sessionId: request.sessionId, result});
    if (!authorized()) return socket.terminate();
    if (target.kind === 'page' && !ownsFrame(target, target.rootFrame, origin)) return deny(request);
    if (method === 'Target.setAutoAttach') {
      if (typeof params.autoAttach !== 'boolean' || params.flatten !== true ||
          typeof params.waitForDebuggerOnStart !== 'boolean' ||
          !Object.keys(params).every(key => ['autoAttach', 'flatten', 'waitForDebuggerOnStart'].includes(key))) {
        return deny(request);
      }
      if (session === root) await pipe.command(method, {autoAttach: params.autoAttach, flatten: true,
        waitForDebuggerOnStart: false, filter: [{type: 'worker', exclude: false}, {exclude: true}]}, root);
      return reply({});
    }
    if (method === 'Target.getTargetInfo' && Object.keys(params).length === 0) {
      return reply(await pipe.command(method, {}, session));
    }
    if (method === 'Page.reload' && session === root &&
        Object.keys(params).every(key => key === 'ignoreCache') &&
        [true, false, undefined].includes(params.ignoreCache)) {
      await reload(params.ignoreCache);
      return reply({});
    }
    const scopedParams = method === 'Network.getCookies' && Object.keys(params).length === 0 ?
      {urls: [`${origin}/`]} : params;
    const evalCommand = method === 'Runtime.evaluate' || method === 'Debugger.evaluateOnCallFrame';
    let wireParams = evalCommand ? evaluation(scopedParams, target, method === 'Debugger.evaluateOnCallFrame') :
      restricted(method, scopedParams, target, origin) ? scopedParams : null;
    trace(method, Boolean(wireParams));
    if (!wireParams) return deny(request);
    if (method === 'Emulation.setDeviceMetricsOverride') {
      // The native DevTools host applies a visible area separately when the
      // frontend sends zero page dimensions. This fixture owns the viewport.
      const width = scopedParams.width || scopedParams.screenWidth;
      const height = scopedParams.height || scopedParams.screenHeight;
      wireParams = {...scopedParams, width, height, dontSetVisibleSize: false};
    }
    if (method === 'Runtime.disable') target.contexts.clear();
    if (method === 'Debugger.disable') target.callFrames.clear();
    if (method === 'Network.disable') target.requests.clear();
    const generation = target.generation;
    const response = await pipe.call(method, wireParams, session);
    if (target.generation !== generation || targets.get(session) !== target) {
      return deny(request, 'Fixture document changed during command');
    }
    if (method === 'Network.getCookies') {
      trace(response.error ? `Network.getCookies protocol error: ${response.error.code}` :
        `Network.getCookies returned ${response.result?.cookies?.length ?? 'unknown'} cookie(s)`);
    }
    if (method === 'Storage.getStorageKey') trace(response.error ? `Storage key protocol: ${response.error.code} ${response.error.message}` : `Storage key valid: ${validOrigin(response.result?.storageKey, origin)}`);
    if (['Storage.getStorageKey', 'Storage.getStorageKeyForFrame'].includes(method) && response.result?.storageKey) {
      const key = response.result.storageKey;
      if (!validOrigin(key, origin)) return deny(request);
      target.storageKeys.set(params.frameId, key);
    }
    send({id, sessionId: request.sessionId, result: response.result, error: response.error});
  }

  async function cleanup() {
    closed = true;
    pipe.events.off('protocol', onProtocol);
    targets.clear();
    clientSessions.clear();
    if (!attachment) return;
    const sessionId = attachment;
    attachment = undefined;
    try {
      await pipe.command('Target.detachFromTarget', {sessionId});
    } catch (error) {
      trace(`detach failed: ${error.message}`);
    }
  }

  socket.on('message', onMessage);
  socket.on('error', () => socket.terminate());
  socket.once('close', () => { void cleanup(); });
  try {
    const {sessionId} = await pipe.command('Target.attachToTarget', {targetId: pipe.primary, flatten: true});
    attachment = sessionId;
    if (closed || !authorized()) {
      await cleanup();
      socket.terminate();
      return;
    }
    const {frameTree} = await pipe.command('Page.getFrameTree', {}, sessionId);
    if (closed || !authorized()) {
      await cleanup();
      socket.terminate();
      return;
    }
    targets.set(sessionId, targetState('page', frameTree));
    root = sessionId;
    pipe.events.on('protocol', onProtocol);
    await pipe.command('Page.enable', {}, root);
    if (closed || !authorized()) {
      await cleanup();
      socket.terminate();
      return;
    }
    ready = true;
    for (const [data, binary] of queued) onMessage(data, binary);
    queued.length = 0;
  } catch (error) {
    trace(`attach failed: ${error.message}`);
    await cleanup();
    socket.terminate();
  }
}
