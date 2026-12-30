// Document grants for the synthetic page and its one class of dedicated worker.
export function validOrigin(url, origin) {
  try { return new URL(url).origin === origin; } catch { return false; }
}

export function ownsFrame(target, frameId, origin) {
  for (let id = frameId; id;) {
    const frame = target.frames.get(id);
    if (!validOrigin(frame?.url, origin)) return false;
    if (id === target.rootFrame) return true;
    id = frame.parentId;
  }
  return false;
}

export function targetState(kind, frameTree) {
  const frames = new Map();
  function seed(tree) {
    frames.set(tree.frame.id, tree.frame);
    for (const child of tree.childFrames ?? []) seed(child);
  }
  if (frameTree) seed(frameTree);
  return {
    kind, rootFrame: frameTree?.frame.id, frames, contexts: new Map(), callFrames: new Set(),
    requests: new Map(), storageKeys: new Map(), generation: 0,
  };
}

function retireFrame(target, frameId) {
  const affected = new Set([frameId]);
  for (const id of affected) {
    for (const [child, frame] of target.frames) {
      if (frame.parentId === id) affected.add(child);
    }
    target.frames.delete(id);
    target.storageKeys.delete(id);
  }
  for (const [id, context] of target.contexts) {
    if (affected.has(context.frameId)) target.contexts.delete(id);
  }
  for (const [id, frame] of target.requests) {
    if (affected.has(frame)) target.requests.delete(id);
  }
  target.callFrames.clear();
  target.generation++;
}

function trackNetwork(method, params, target, origin) {
  if (!params.requestId) return true;
  if (method === 'Network.requestWillBeSent') {
    const frame = target.frames.get(params.frameId);
    // A request for a pending new document is outside the current grant until it commits.
    if (validOrigin(params.request.url, origin) && (target.kind === 'worker' ||
        ownsFrame(target, params.frameId, origin) && frame.loaderId === params.loaderId)) {
      target.requests.set(params.requestId, params.frameId);
    } else target.requests.delete(params.requestId);
  } else if (method === 'Network.responseReceived' && !validOrigin(params.response.url, origin)) {
    target.requests.delete(params.requestId);
  }
  return target.requests.has(params.requestId);
}

const eventDomains = new Set(`
  Accessibility CSS DOM DOMStorage Debugger Emulation Inspector Log Network Overlay Page Runtime Security
`.trim().split(/\s+/));

export function trackEvent({method, params}, target, origin) {
  const domain = method.split('.')[0];
  if (domain === 'Network') return trackNetwork(method, params, target, origin);
  switch (method) {
    case 'Page.frameAttached':
      if (target.frames.has(params.parentFrameId) && !target.frames.has(params.frameId)) {
        target.frames.set(params.frameId, {parentId: params.parentFrameId});
      }
      break;
    case 'Page.frameNavigated': {
      const frame = params.frame;
      const previous = target.frames.get(frame.id);
      if (previous?.loaderId !== frame.loaderId || validOrigin(previous?.url, origin) !== validOrigin(frame.url, origin)) {
        retireFrame(target, frame.id);
      }
      if (frame.id === target.rootFrame || target.frames.has(frame.parentId)) target.frames.set(frame.id, frame);
      break;
    }
    case 'Page.frameDetached': retireFrame(target, params.frameId); break;
    case 'Runtime.executionContextsCleared':
      target.contexts.clear();
      target.callFrames.clear();
      break;
    case 'Runtime.executionContextDestroyed': target.contexts.delete(params.executionContextId); break;
    case 'Runtime.executionContextCreated': {
      const {id, uniqueId, auxData, origin: contextOrigin} = params.context;
      if (!validOrigin(contextOrigin, origin) ||
          target.kind !== 'worker' && !(auxData?.isDefault && ownsFrame(target, auxData.frameId, origin))) return false;
      target.contexts.set(id, {uniqueId, frameId: auxData?.frameId});
      break;
    }
    case 'Debugger.paused': target.callFrames = new Set(params.callFrames.map(frame => frame.callFrameId)); break;
    case 'Debugger.resumed': target.callFrames.clear(); break;
  }
  return eventDomains.has(domain);
}
