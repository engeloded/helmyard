import * as cp from 'node:child_process'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { test, expect } from '@playwright/test'
import { openSessionList, authenticate, daemonApi, kill, launch, loadState } from './helpers'

// What a session tells others, through the real command line: its progress on the group, its
// events, and the pause that a usage limit makes of it.

const cli = (...args: string[]) => {
  const { bin, env } = loadState()
  const done = cp.spawnSync(bin, args, { env, encoding: 'utf8' })
  return { code: done.status, out: done.stdout + done.stderr }
}

test('@small a report is shown above the sessions, a pause on its session, and both can be waited for', async ({ page, isMobile }, info) => {
  const session = await launch('claude', 'work with a report')
  cli('group', 'reported work', '--session', session.id)
  const report = (...args: string[]) => cli('progress', '--session', session.id, ...args)
  expect(report('--title', 'Build the shed', '--step', 'plan', '--step', 'build', '--step', 'paint', '--current', '2', '--link', 'the plan=https://x.example/plan')).toEqual({
    code: 0,
    out: 'shown on name:reported work\n',
  })
  await authenticate(page)
  const panel = page.getByRole('main').getByRole('region', { name: 'Progress', exact: true }).getByRole('group', { name: 'Progress: Build the shed' })
  await expect(panel.getByText('2 of 3')).toBeVisible()
  report('--current', '3', '--blocker', 'no paint left')
  await expect(panel.getByText('3 of 3')).toBeVisible()
  await expect(panel.getByText('no paint left')).toBeVisible()

  // The limit is what the agent writes down itself.
  const conversation = async () => (await daemonApi().get<{ session: { session_id: string } }>(`/sessions/${session.id}`)).session.session_id
  await expect.poll(conversation).not.toBe('')
  const transcript = path.join(loadState().home, '.claude', 'projects', 'e2e', `${await conversation()}.jsonl`)
  const line = (more: object) => fs.appendFileSync(transcript, JSON.stringify({ type: 'assistant', timestamp: new Date().toISOString(), ...more }) + '\n')
  const resetsAt = Math.floor(Date.now() / 1000) + 3600
  line({ isApiErrorMessage: true, error: 'rate_limit', apiError: 'usage_limit_reached', quotaLimits: { resetsAt, rateLimitType: 'five_hour' }, message: { model: '<synthetic>', content: [] } })
  await openSessionList(page)
  const row = page.getByRole('main').locator(`[data-session="${session.id}"]`)
  const pause = row.getByText(isMobile ? /^paused until / : /^Paused by its 5-hour usage limit until /)
  await expect(pause).toBeVisible()
  const waited = cli('wait', session.id, '--timeout', '20s')
  expect(waited.code).toBe(0)
  expect(waited.out).toContain('needs_you (usage_limit)')
  await page.screenshot({ path: info.outputPath('signals.png'), fullPage: true })

  line({ message: { model: 'a-model', content: [{ type: 'text', text: 'on it' }] } })
  await expect(pause).toHaveCount(0)
  // A refused request names no time, and whoever waits is not told of it at once.
  line({ isApiErrorMessage: true, error: 'rate_limit', message: { model: '<synthetic>', content: [] } })
  const rateLimit = row.getByText(isMobile ? 'stopped by a rate limit' : 'Stopped by a rate limit.', { exact: true })
  await expect(rateLimit).toBeVisible()
  expect(cli('events', '--session', session.id).out).not.toContain('rate_limit')
  line({ message: { model: 'a-model', content: [{ type: 'text', text: 'on it' }] } })
  await expect(rateLimit).toHaveCount(0)
  expect(cli('wait', session.id, '--for', 'crashed', '--timeout', '1s').code).toBe(4)

  await page.getByRole('link', { name: 'Overview', exact: true }).click()
  await panel.getByRole('button', { name: 'Remove the progress Build the shed' }).click()
  await expect(panel).toHaveCount(0)
  await kill(session.id)
  await expect.poll(() => cli('events', '--session', session.id).out).toMatch(/started \(new\)[^]*needs_you \(usage_limit\)[^]*stopped \(requested\)/)
})
