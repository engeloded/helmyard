import { defineConfig } from '@playwright/test'

// The pictures and the clips of the website. Run it with make-media.sh, which gives it a private
// machine to run in: not part of the tests.
export default defineConfig({
  testDir: '.',
  testMatch: 'media.ts',
  outputDir: '/tmp/demo-results',
  workers: 1,
  timeout: 400_000,
  expect: { timeout: 15_000 },
  reporter: 'list',
})
