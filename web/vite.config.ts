import { defineConfig } from 'vitest/config'
import react from '@vitejs/plugin-react'
import { VitePWA } from 'vite-plugin-pwa'
import path from 'path'
import { pwaConfig } from './src/pwa/pwaConfig'

export default defineConfig({
  plugins: [react(), VitePWA(pwaConfig)],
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
