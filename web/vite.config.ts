import { defineConfig } from 'vitest/config'
import react from '@vitejs/plugin-react'
import { VitePWA } from 'vite-plugin-pwa'
import path from 'path'
import type { Plugin } from 'vite'
import { pwaConfig } from './src/pwa/pwaConfig'

const REGISTER = 'virtual:pwa-register'
const pwaPlugins = VitePWA(pwaConfig)

/** The plugin names its module like a file at the root of the disk, "/@vite-plugin-pwa/...". The path
 *  from the build's folder to it goes into the names of the chunks, which would then depend on where
 *  the build runs. A release must be the same everywhere, so the module gets a name without a path. */
const pwaRegisterWithoutPath: Plugin = {
  name: 'sessionbay:pwa-register',
  enforce: 'pre',
  resolveId: (id) => (id === REGISTER ? `\0${REGISTER}` : undefined),
  load(id) {
    if (id !== `\0${REGISTER}`) return undefined
    const load = pwaPlugins.find((plugin) => plugin.name === 'vite-plugin-pwa')?.load
    if (typeof load !== 'object') throw new Error('vite-plugin-pwa has changed: see vite.config.ts')
    return load.handler.call(this, `/@vite-plugin-pwa/${REGISTER}`)
  },
}

export default defineConfig({
  plugins: [pwaRegisterWithoutPath, react(), pwaPlugins],
  resolve: {
    alias: {
      '@': path.resolve(import.meta.dirname, './src'),
    },
  },
  build: {
    rolldownOptions: {
      output: {
        manualChunks(id) {
          // The terminal's code is large and only its page needs it.
          if (
            id.includes('node_modules/@xterm/') ||
            id.includes('node_modules/xterm')
          ) {
            return 'vendor-terminal'
          }
          return undefined
        },
      },
    },
  },
  test: {
    globals: true,
    environment: 'jsdom',
    setupFiles: ['./src/setupTests.ts'],
    include: ['src/**/*.test.{ts,tsx}'],
    testTimeout: 15000,
    coverage: {
      include: ['src/**/*.{ts,tsx}'],
      exclude: ['src/__tests__/**', 'src/**/*.test.{ts,tsx}', 'src/setupTests.ts', 'src/**/*.d.ts'],
      reporter: ['text-summary', 'html', 'lcov', 'json-summary'],
      // What passes today, rounded down. Raise them as the numbers grow, never lower them.
      thresholds: { statements: 83, branches: 80, functions: 80, lines: 84 },
    },
  },
})
