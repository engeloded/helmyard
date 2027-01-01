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

// The bundled editor uses :host-context for two cosmetic rules. CSSOM insertion
// throws in browsers without that selector, which would prevent Sources opening.
if (!CSS.supports('selector(:host-context(.pretty-printed))')) {
  const insertRule = CSSStyleSheet.prototype.insertRule;
  const optionalEditorStyle = /:host-context\(\.(?:pretty-printed|breakpoints-deactivated)\)/g;
  CSSStyleSheet.prototype.insertRule = function(rule, index) {
    try {
      return insertRule.call(this, rule, index);
    } catch (error) {
      const compatibleRule = rule.replace(optionalEditorStyle, ':not(*)');
      if (error.name === 'SyntaxError' && compatibleRule !== rule) {
        return insertRule.call(this, compatibleRule, index);
      }
      throw error;
    }
  };
}
