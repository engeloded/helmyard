import { expect, test, type Page } from '@playwright/test'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { SCREENS, SHOTS, start } from './model-talk'
import { sessionURL } from './chat-talk'
import { kill, loadState } from './helpers'
import { STORAGE_ENV } from './state'

// The commands that an agent has left running, as Chat lists them. They are real processes below
// the session's terminal, started the way each agent starts its own.

const { phone, 'phone on its side': side, desktop } = SCREENS
const VIEWS = { phone, 'narrow phone': { ...phone, viewport: { width: 360, height: 740 } }, 'phone on its side': side, desktop }
const LONG = `npm run dev -- --host 127.0.0.1 --port 5199 --config ${'configs/a-folder-with-a-long-name/'.repeat(6)}vite.config.ts`

for (const engine of ['chromium', 'webkit'] as const) {
  for (const agent of ['claude', 'codex'] as const) {
    test(`${agent}: the commands that go on in the background in ${engine}`, async ({ playwright }) => {
      test.setTimeout(180_000)
      const dir = fs.mkdtempSync(path.join(loadState().home, 'running-'))
      const goesOn = (name: string) => `while [ ! -e ${dir}/${name}.ends ]; do sleep 0.2; done`
      const ends = (name: string) => fs.writeFileSync(path.join(dir, `${name}.ends`), '')
      const prints = `printf 'VITE ready\\n\\033[32mLocal\\033[0m http://127.0.0.1:5199\\nchecked 1\\rchecked 25\\n${'x'.repeat(700)}\\n'`
      const talk = await start(agent, (conversation) => {
        const tasks = path.join(dir, conversation, 'tasks')
        fs.mkdirSync(tasks, { recursive: true })
        const run = (name: string) =>
          agent === 'claude'
            ? `bash -c "$(cat ${dir}/${name}.sh)" >${tasks}/${name}.output 2>&1 &`
            : `CODEX_THREAD_ID=${conversation} CODEX_TOOL_CALL_ID=exec-${name} bash -c "$(cat ${dir}/${name}.sh)" >/dev/null 2>&1 &`
        fs.writeFileSync(path.join(dir, 'dev.sh'), `${prints}; ${goesOn('dev')}`)
        fs.writeFileSync(path.join(dir, 'tests.sh'), goesOn('tests'))
        return `${run('dev')}\n${run('tests')}\nwait\n`
      })
      const line = (entry: object) => fs.appendFileSync(talk.file, `${JSON.stringify({ timestamp: new Date().toISOString(), ...entry })}\n`)
      if (agent === 'claude') {
        for (const [task, command] of [['dev', LONG], ['tests', 'go test ./internal/chat']]) {
          line({ type: 'assistant', message: { role: 'assistant', content: [{ type: 'tool_use', id: `toolu_${task}`, name: 'Bash', input: { command } }] } })
          line({ type: 'user', message: { role: 'user', content: [{ type: 'tool_result', tool_use_id: `toolu_${task}`, content: 'It runs' }] }, toolUseResult: { stdout: '', stderr: '', backgroundTaskId: task } })
        }
      } else {
        // The first stands in the call as it is. The other was put together there.
        line({ type: 'response_item', payload: { type: 'custom_tool_call', name: 'exec', input: `await tools.exec_command({cmd: ${JSON.stringify(fs.readFileSync(path.join(dir, 'dev.sh'), 'utf8'))}}); await tools.exec_command({cmd: load("tests")})` } })
        line({ type: 'response_item', payload: { type: 'custom_tool_call_output', output: 'It runs' } })
      }
      talk.answers(84_000)

      const browser = await playwright[engine].launch()
      try {
        for (const [screen, options] of Object.entries(VIEWS)) {
          for (const theme of ['light', 'dark'] as const) {
            const ctx = await browser.newContext({ ...options, serviceWorkers: 'block', storageState: process.env[STORAGE_ENV], colorScheme: theme })
            ctx.setDefaultTimeout(20_000)
            const page = await ctx.newPage()
            const shot = async (what: string) => {
              if (!SHOTS) return
              await page.waitForTimeout(500) // the sheet slides in
              await page.screenshot({ path: path.join(SHOTS, `running-${agent}-${screen.replaceAll(' ', '-')}-${engine}-${theme}-${what}.png`) })
            }
            await page.goto(`${sessionURL(talk.id)}?view=chat`)
            const button = page.getByRole('button', { name: /^\d running commands?$/ })
            await expect(button).toHaveText('2 running', { timeout: 30_000 })
            const press = () => (screen === 'desktop' ? button.click() : button.tap())
            const isSheet = (options.viewport?.width ?? 0) < 768
            if (screen !== 'desktop') expect((await button.boundingBox())!.height).toBeGreaterThanOrEqual(44)
            await clearOfContext(page)
            await shot('box')
            await press()
            const list = page.getByRole(isSheet ? 'dialog' : 'region', { name: 'Running commands' })
            const [first, second] = [list.getByRole('listitem').first(), list.getByRole('listitem').nth(1)]
            await expect(list.getByRole('listitem')).toHaveCount(2)
            await expect(first.getByText(/^Since /)).toBeVisible()
            if (agent === 'claude') {
              await expect(first.locator('pre')).toHaveText(new RegExp(`^VITE ready\\nLocal http://127\\.0\\.0\\.1:5199\\nchecked 25\\nx{300}…$`))
              await expect(first.getByText('npm run dev')).toBeVisible()
              await expect(second.getByText('No output yet.')).toBeVisible()
            } else {
              await expect(first.getByText('VITE ready')).toBeVisible()
              await expect(second.getByText(/^\S+ …$/)).toBeVisible()
              await expect(list.getByText('Codex shows its output when the command ends.')).toHaveCount(2)
            }
            await expect(list.getByRole('button', { name: /stop/i })).toHaveCount(0)
            expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `${screen} is as wide as the page`).toBe(true)
            await shot('list')
            await keysClose(page, list, button)
            await ctx.close()
          }
        }

        const page = await browser.newPage({ ...desktop, storageState: process.env[STORAGE_ENV] })
        await page.goto(`${sessionURL(talk.id)}?view=chat`)
        const button = page.getByRole('button', { name: /^\d running commands?$/ })
        await button.click()
        // A subagent has its button in the same row.
        const folder = talk.file.replace(/\.jsonl$/, '/subagents')
        if (agent === 'claude') {
          line({ type: 'assistant', message: { role: 'assistant', content: [{ type: 'tool_use', id: 'toolu_a', name: 'Agent', input: { description: 'Looks around', prompt: 'Look' } }] } })
          fs.mkdirSync(folder, { recursive: true })
          fs.writeFileSync(path.join(folder, 'agent-a1.meta.json'), JSON.stringify({ agentType: 'Explore', description: 'Looks around', toolUseId: 'toolu_a' }))
          fs.writeFileSync(path.join(folder, 'agent-a1.jsonl'), `${JSON.stringify({ type: 'user', isSidechain: true, timestamp: new Date().toISOString(), message: { role: 'user', content: 'Look' } })}\n`)
          await expect(page.getByRole('button', { name: /^\d (sub)?agents?$/ })).toBeVisible({ timeout: 15_000 })
          for (const { viewport } of Object.values(VIEWS)) {
            await page.setViewportSize(viewport!)
            await clearOfContext(page)
          }
          await page.setViewportSize(desktop.viewport!)
        }
        ends('tests')
        await expect(button).toHaveText('1 running', { timeout: 15_000 })
        await expect(page.getByRole('region', { name: 'Running commands' }).getByRole('listitem')).toHaveCount(1)
        ends('dev')
        await expect(button).toHaveCount(0, { timeout: 15_000 })
        await expect(page.getByRole('region', { name: 'Running commands' })).toHaveCount(0)
      } finally {
        ends('dev')
        ends('tests')
        await browser.close()
        await kill(talk.id)
      }
    })
  }
}

/** The size of the conversation, on the border of the message box, covers no button above it. */
async function clearOfContext(page: Page) {
  const buttons = page.getByRole('button', { name: /running command|agents?$|^Stop/ })
  // Resize updates the composer and the controls. Measure them together as the layout settles.
  await expect.poll(() => buttons.evaluateAll((controls) => {
    const [chip, duplicate] = document.querySelectorAll('[data-chat-context]')
    if (!chip?.getClientRects().length || duplicate || controls.length === 0) {
      return ['Exactly one visible context chip and at least one control are required']
    }
    const top = chip.getBoundingClientRect().top
    return controls.flatMap((control) => {
      const overlap = control.getBoundingClientRect().bottom - top
      return overlap > 1 ? [`${control.textContent?.trim()} overlaps the context by ${overlap}px`] : []
    })
  })).toEqual([])
}

/** The list takes the focus of the Tab key, and Escape closes it. */
async function keysClose(page: Page, list: ReturnType<Page['getByRole']>, button: ReturnType<Page['getByRole']>) {
  await list.getByRole('list').focus()
  await expect(list.getByRole('list')).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(list).toHaveCount(0)
  await expect(button).toHaveAttribute('aria-expanded', 'false')
}
