import '@testing-library/jest-dom/vitest'

// jsdom has no font loading: every font is there at once.
if (typeof document !== 'undefined')
  Object.defineProperty(document, 'fonts', { configurable: true, value: Object.assign(new Set(), { check: () => true, load: async () => [] }) })
