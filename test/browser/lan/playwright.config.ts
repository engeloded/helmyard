import { defineConfig } from '../../../web/node_modules/@playwright/test/index.mjs'

export default defineConfig({
  testDir: '.',
  outputDir: process.env.SESSIONBAY_LAN_RESULTS,
  workers: 1,
  retries: 0,
  timeout: 720_000,
  expect: { timeout: 12_000 },
  use: { browserName: 'chromium', viewport: { width: 1440, height: 900 }, actionTimeout: 12_000 },
})
