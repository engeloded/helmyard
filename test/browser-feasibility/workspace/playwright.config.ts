import { defineConfig } from '@playwright/test'

export default defineConfig({
  testMatch: ['cleanup.spec.ts', 'split.spec.ts'],
  outputDir: process.env.SPLIT_TEST_OUTPUT,
  workers: 1,
  retries: 0,
  timeout: 120_000,
  expect: { timeout: 12_000 },
  reporter: 'list',
  use: {
    viewport: { width: 1440, height: 900 },
    serviceWorkers: 'block',
    screenshot: 'only-on-failure',
    launchOptions: { chromiumSandbox: true },
  },
})
