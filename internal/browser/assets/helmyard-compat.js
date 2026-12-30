// Load only inside hosted DevTools. Firefox and Safari provide document selection
// without Chromium's ShadowRoot method.
if (typeof ShadowRoot.prototype.getSelection !== 'function') {
  Object.defineProperty(ShadowRoot.prototype, 'getSelection', {
    configurable: true,
    writable: true,
    value() {
      return this.ownerDocument.getSelection();
    },
  });
}
