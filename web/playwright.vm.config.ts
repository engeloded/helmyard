import { defineConfig } from '@playwright/test'

// Browsers of this host against SessionBay in a virtual machine: see test/vm/run.sh, which starts these.
// The names and addresses of the machine are real to the browser and lead to the forwarded ports.
const { SESSIONBAY_VM_PORT: port, SESSIONBAY_VM_HTTPS: https } = process.env

export default defineConfig({
  testDir: './e2e-vm',
  testMatch: '*.vm.spec.ts',
  outputDir: `${process.env.SESSIONBAY_VM}/results`,
  workers: 1,
  retries: 0,
  timeout: 120_000,
  expect: { timeout: 20_000 },
  reporter: 'list',
  use: {
    actionTimeout: 20_000,
    navigationTimeout: 20_000,
    viewport: { width: 1440, height: 900 },
    ignoreHTTPSErrors: true, // the authority is known to the machine alone
    launchOptions: { args: [`--host-resolver-rules=MAP 10.0.2.15:${port} 127.0.0.1:${port}, MAP sessionbay.test:443 127.0.0.1:${https}`] },
  },
})
