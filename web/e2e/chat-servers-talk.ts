import { expect, test, type Page } from '@playwright/test'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { SCREENS, SHOTS, start } from './model-talk'
import { capturePane, log, sessionURL } from './chat-talk'
import { kill } from './helpers'
import { STORAGE_ENV } from './state'

// The agent's MCP servers in Chat: Claude's own menu of them, and what Codex answers.

const { phone, 'phone on its side': side, desktop } = SCREENS
const VIEWS = { phone, 'narrow phone': { ...phone, viewport: { width: 360, height: 740 } }, 'phone on its side': side, desktop }

type Agent = 'claude' | 'codex'
type View = keyof typeof VIEWS

export function testChatServers(agents: readonly Agent[], views: readonly View[]) {
  for (const engine of ['webkit', 'chromium'] as const) {
    for (const agent of agents) {
      for (const screen of views) {
        const options = VIEWS[screen]
        test(`${agent}: the MCP servers on a ${screen} in ${engine}`, async ({ playwright }) => {
          test.setTimeout(150_000)
          const talk = await start(agent)
          if (agent === 'codex') fs.writeFileSync(`${talk.file}.slow`, '')
          const touch = screen !== 'desktop'
          const browser = await playwright[engine].launch()
          try {
            for (const theme of ['light', 'dark'] as const) {
              const ctx = await browser.newContext({ ...options, serviceWorkers: 'block', storageState: process.env[STORAGE_ENV], colorScheme: theme })
              ctx.setDefaultTimeout(20_000)
              const page = await ctx.newPage()
              // No answer to the page may have what a server's configuration keeps.
              const leaks: string[] = []
              page.on('response', async (r) => {
                if (r.url().includes('/chat/') && (await r.text().catch(() => '')).includes('SECRET')) leaks.push(r.url())
              })
              const press = (what: ReturnType<Page['getByRole']>) => (touch ? what.tap() : what.click())
              const card = (name: string) => page.getByRole('region', { name, exact: true })
              const tap = (name: string, button: string | RegExp) => press(card(name).getByRole('button', { name: button }))
              const shot = async (what: string) => {
                const wide = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
                expect(wide, 'nothing is wider than the screen').toBeLessThanOrEqual(0)
                if (!SHOTS) return
                await page.waitForTimeout(300)
                await page.screenshot({ path: path.join(SHOTS, `servers-${agent}-${screen.replaceAll(' ', '-')}-${engine}-${theme}-${what}.png`) })
              }
              const open = async () => {
                await press(page.getByRole('button', { name: 'Commands', exact: true }))
                await press(page.getByRole(touch ? 'button' : 'menuitem', { name: /^\/mcp/ }))
              }
              await page.goto(`${sessionURL(talk.id)}?view=chat`)
              const list = card('MCP servers')
              // The menu is in sight before its command has arrived, here for longer than usual.
              const messages = '**/chat/messages'
              if (agent === 'claude') {
                await page.route(messages, async (route) => {
                  const answer = await route.fetch()
                  await page.waitForTimeout(2500)
                  await route.fulfill({ response: answer })
                })
              }
              await open()
              // Codex writes one line until its slowest server has answered, here for longer than an answer settles.
              if (agent === 'codex') {
                await expect(list).toContainText('Waiting for the servers to answer')
                await shot('loading')
              }
              await expect(list).toContainText('Needs sign-in', { timeout: 20_000 })
              if (agent === 'claude') {
                const docs = list.getByRole('button', { name: /^docs/ })
                const height = async () => (await list.boundingBox())!.height
                await expect(list.getByText('Opening…')).toBeVisible()
                await expect(docs).toHaveAttribute('aria-disabled', 'true')
                const before = await height()
                await shot('opening')
                await expect(list.getByText('Opening…')).toHaveCount(0)
                await expect(docs).toHaveAttribute('aria-disabled', 'false')
                expect(await height()).toBe(before)
                await page.unroute(messages)
              }
              await shot('list')

              if (agent === 'codex') {
                await expect(list).toContainText('codex mcp login calendar')
                await tap('MCP servers', 'Show tools')
                await press(list.locator('summary'))
                await expect(list.getByText('search_docs')).toBeVisible({ timeout: 20_000 })
                await shot('tools')
                await tap('MCP servers', 'Close')
                await expect(list).toHaveCount(0)
                expect(leaks).toEqual([])
                await ctx.close()
                continue
              }

              const small = await list.getByRole('button', { name: /^docs/ }).evaluate((el) => el.getBoundingClientRect().height)
              if (touch) expect(small).toBeGreaterThanOrEqual(44)
              await tap('MCP servers', /^docs/)
              await expect(card('docs')).toContainText('✔ connected')
              await expect(card('docs')).toContainText('Also counts for other sessions in this project.')
              await shot('server')
              await tap('docs', 'View tools')
              await expect(card('Tools of docs')).toContainText('destructive')
              await shot('tools')
              await tap('Tools of docs', /^read_page/)
              await expect(card('read_page')).toContainText('mcp__docs__read_page')
              await tap('read_page', /^Back/)
              await tap('Tools of docs', /^Back/)
              await tap('docs', 'Disable in this project')
              await expect(list.getByRole('button', { name: /^docs/ })).toContainText('Off')
              await tap('MCP servers', /^docs/)
              await tap('docs', 'Enable')
              await expect(list.getByRole('button', { name: /^docs/ })).toContainText('Connected')

              await tap('MCP servers', /^calendar/)
              await tap('calendar', 'Authenticate')
              const signIn = card('Sign in to calendar')
              const link = signIn.getByRole('link', { name: 'Open the sign-in page' })
              await expect(link).toHaveAttribute('href', /^https:\/\/calendar\.example\/authorize\?.*state=S1$/)
              await shot('sign-in')
              const field = signIn.getByRole('textbox')
              await field.fill('http://localhost:4978/callback?code=C1&state=other')
              await tap('Sign in to calendar', 'Finish sign-in')
              await expect(signIn).toContainText('not where this sign-in ends')
              expect(capturePane(talk.tmux)).not.toContain('code=C1')
              if (theme === 'light') {
                await tap('Sign in to calendar', /^Back/)
                await tap('calendar', /^Back/)
                await tap('MCP servers', /^Close/)
              } else {
                await field.fill('http://localhost:4978/callback?code=C1&state=S1')
                await tap('Sign in to calendar', 'Finish sign-in')
              }
              await expect(page.getByRole('region', { name: /MCP servers|calendar/ })).toHaveCount(0)
              await expect(page.getByRole('textbox', { name: 'Message' })).toBeVisible()
              if (theme === 'dark') {
                await open()
                await expect(list.getByRole('button', { name: /^calendar/ })).toContainText('Connected · 40 tools')
                await tap('MCP servers', /^bookings/)
                await tap('bookings', 'Reconnect')
                await expect(log(page).getByText('Reconnected to bookings.')).toBeVisible()
              }
              expect(leaks).toEqual([])
              await ctx.close()
            }
            expect(fs.existsSync(`${talk.file}.default`)).toBe(false)
          } finally {
            await browser.close()
            await kill(talk.id)
          }
        })
      }
    }
  }
}
