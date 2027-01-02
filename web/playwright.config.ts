import { defineConfig, devices } from '@playwright/test'

// Browser tests against the real daemon (bin/sessionbay, built by "make build") with a real tmux of
// their own and fake agents: see e2e/setup.ts. One worker: the specs share the daemon.
const iPhone = devices['iPhone 13']

export default defineConfig({
  testDir: './e2e',
  testMatch: '*.e2e.spec.ts',
  outputDir: './test-results',
  fullyParallel: false,
  workers: 1,
  retries: 0,
  timeout: 60_000,
  expect: { timeout: 10_000 },
  globalSetup: './e2e/setup.ts',
  // CI runs parts of the suite side by side, and makes one report of their blobs.
  reporter: process.env.CI ? [['github'], ['list'], ['blob']] : 'list',
  use: {
    actionTimeout: 15_000,
    navigationTimeout: 15_000,
    trace: 'retain-on-failure',
    // The login that the setup made. Set by then in every worker, which reads this file anew.
    storageState: process.env.SESSIONBAY_E2E_STORAGE,
  },
  projects: [
    { name: 'desktop', testIgnore: ['phone.e2e.spec.ts', 'back-layers.e2e.spec.ts', 'back-routes.e2e.spec.ts'], use: { viewport: { width: 1440, height: 900 } } },
    {
      name: 'phone',
      testMatch: ['phone.e2e.spec.ts', 'login.e2e.spec.ts', 'push.e2e.spec.ts', 'home.e2e.spec.ts', 'sessions.e2e.spec.ts', 'label.e2e.spec.ts', 'tasks.e2e.spec.ts', 'tasks-sources.e2e.spec.ts', 'task-settings.e2e.spec.ts', 'canopy.e2e.spec.ts', 'shells.e2e.spec.ts', 'settings.e2e.spec.ts', 'rich.e2e.spec.ts', 'signals.e2e.spec.ts', 'setup.e2e.spec.ts', 'setup-tasks.e2e.spec.ts', 'agent-settings.e2e.spec.ts', 'resume.e2e.spec.ts', 'page.e2e.spec.ts', 'folder.e2e.spec.ts', 'update.e2e.spec.ts', 'editor-update.e2e.spec.ts', 'back-layers.e2e.spec.ts', 'back-routes.e2e.spec.ts', 'devices.e2e.spec.ts', 'remote.e2e.spec.ts', 'remote-tailscale.e2e.spec.ts', 'remote-cloudflare.e2e.spec.ts', 'alert-switches.e2e.spec.ts', 'pulls.e2e.spec.ts'],
      // The pixel density stays 1: Chromium imitates a higher one without telling the terminal's canvas.
      use: { viewport: iPhone.viewport, userAgent: iPhone.userAgent, isMobile: true, hasTouch: true },
    },
  ],
})
