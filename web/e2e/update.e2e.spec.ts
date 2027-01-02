import { test, expect, type Page } from '@playwright/test'
import * as cp from 'node:child_process'
import * as fs from 'node:fs'
import * as http from 'node:http'
import type { AddressInfo } from 'node:net'
import * as path from 'node:path'
import { fileURLToPath } from 'node:url'
import { layersGone } from './helpers'
import { makeRun } from './setup'
import { STATE_ENV } from './state'

// The offer of a new release. The daemon is a build that takes itself for release 1.0.0, and asks a
// server of this file in place of GitHub. That an update installs, and goes back, is tested with the
// real installers in packaging/update_test.go: here nothing is installed.

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..')
let run: Awaited<ReturnType<typeof makeRun>>
let shared: string | undefined
let folder: string
let releases: http.Server
const asked: string[] = []

test.beforeAll(async () => {
  shared = process.env[STATE_ENV]
  folder = fs.mkdtempSync('/tmp/sessionbay-update-')
  releases = http.createServer((request, answer) => {
    asked.push(`${request.url} ${request.headers['user-agent']}`)
    if (request.url === '/releases/latest') answer.writeHead(302, { Location: '/releases/tag/v1.1.0' })
    answer.end('<h1>Notes of 1.1.0</h1>')
  })
  await new Promise<void>((done) => releases.listen(0, '127.0.0.1', done))
  const bin = path.join(folder, 'sessionbay')
  cp.execFileSync('go', ['build', '-ldflags', '-X main.version=1.0.0', '-o', bin, './cmd/sessionbay'], { cwd: ROOT })
  const usual = process.env.SESSIONBAY_E2E_BIN
  process.env.SESSIONBAY_E2E_BIN = bin
  try {
    run = await makeRun(() => 'updates: { check: false }\n', { SESSIONBAY_RELEASES_URL: `http://127.0.0.1:${(releases.address() as AddressInfo).port}` })
  } finally {
    if (usual === undefined) delete process.env.SESSIONBAY_E2E_BIN
    else process.env.SESSIONBAY_E2E_BIN = usual
  }
})

test.afterAll(async () => {
  try {
    await run?.teardown()
  } finally {
    releases.close()
    if (shared !== undefined) process.env[STATE_ENV] = shared
    fs.rmSync(folder, { recursive: true, force: true })
  }
})

const offer = (page: Page) => page.getByText('SessionBay 1.1.0 is available', { exact: true })

test('a new release is offered once, with its notes, and nothing is installed without a click', async ({ page, context }, info) => {
  await context.clearCookies()
  await context.addCookies(run.cookies)
  const { baseURL } = run.state
  await page.goto(baseURL + '/settings/general')
  const version = page.getByRole('region', { name: 'Version of SessionBay' })
  await expect(version).toContainText('SessionBay 1.0.0')
  await version.getByRole('button', { name: 'Check for updates' }).click()
  await expect(version).toContainText('SessionBay 1.1.0 is available')
  // This daemon runs by hand from a folder of its own.
  await expect(offer(page)).toBeVisible()
  await expect(page.getByRole('button', { name: 'Update', exact: true })).toHaveCount(0)
  expect((await page.request.post(baseURL + '/api/update', { headers: { Origin: baseURL }, data: { version: '1.1.0' } })).status()).toBe(409)
  expect(asked.every((one) => one === '/releases/latest sessionbay')).toBe(true)

  // As the installed service has it. The answers of the daemon are changed on their way.
  let job: object | undefined
  let isAway = false
  const posted: unknown[] = []
  await page.route('**/api/healthz', async (route) => {
    if (isAway) return route.abort()
    const answer = await route.fetch()
    const body = (await answer.json()) as { update: Record<string, unknown> }
    delete body.update.by_hand
    await route.fulfill({ json: { ...body, update: { ...body.update, job } } })
  })
  await page.route('**/api/update', async (route) => {
    posted.push(route.request().postDataJSON())
    job = { from: '1.0.0', to: '1.1.0', phase: 'installing', running: true, started_at: '2030-01-02T03:04:05Z' }
    await route.fulfill({ status: 202, json: { current: '1.0.0', check: true, job } })
  })
  await page.goto(baseURL + '/settings/general')
  await version.getByRole('button', { name: 'Update to 1.1.0…' }).click()
  await expect(version).toContainText('Your sessions keep running.')
  await version.getByRole('button', { name: 'Cancel' }).click()
  await layersGone(page)
  await page.goto(baseURL + '/')
  await expect(page.getByRole('button', { name: 'Later' })).toBeVisible()
  await page.waitForTimeout(500) // it slides in
  await page.screenshot({ path: info.outputPath('offer.png') })
  const notes = context.waitForEvent('page')
  await page.getByRole('link', { name: 'Release notes' }).click()
  await expect((await notes).getByRole('heading', { name: 'Notes of 1.1.0' })).toBeVisible()
  expect(posted).toEqual([])

  await page.getByRole('button', { name: 'Update', exact: true }).click()
  await expect(page.getByText('Installing SessionBay 1.1.0…', { exact: true })).toBeVisible()
  expect(posted).toEqual([{ version: '1.1.0' }])
  // The daemon restarts: that is no failure to tell of.
  const missed = page.waitForEvent('requestfailed', (request) => request.url().endsWith('/api/healthz'))
  isAway = true
  await missed
  await page.waitForTimeout(500)
  await expect(page.getByText('Daemon Unreachable')).toHaveCount(0)
  await page.screenshot({ path: info.outputPath('installing.png') })
  job = { ...job, phase: 'done', running: false }
  isAway = false
  await expect(page.getByText('SessionBay was updated to 1.1.0', { exact: true })).toBeVisible()
  // The offer was answered in this browser.
  await page.reload()
  await expect(page.getByRole('button', { name: 'Search or start anything' }).first()).toBeVisible()
  await page.waitForTimeout(1000)
  await expect(offer(page)).toHaveCount(0)
})
