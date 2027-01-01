import { defineConfig } from '../../../web/node_modules/@playwright/test/index.mjs'

export default defineConfig({
  testDir: '.',
  outputDir: process.env.SESSIONBAY_INSPECTOR_RESULTS,
  workers: 1,
  retries: 0,
  timeout: process.env.SESSIONBAY_INSPECTOR_RUNTIME ? 120_000 : 720_000,
  expect: { timeout: 8_000 },
  use: { viewport: { width: 1720, height: 900 }, actionTimeout: 8_000 },
  projects: ['chromium', 'firefox', 'webkit'].map((browserName) => ({
    name: browserName,
    testIgnore: browserName === 'chromium' ? [] : ['**/responsiveness.spec.ts'],
    use: { browserName: browserName as 'chromium' | 'firefox' | 'webkit' },
  })),
})
