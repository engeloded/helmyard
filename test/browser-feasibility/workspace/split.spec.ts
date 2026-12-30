import { expect, test } from '@playwright/test'
import { authenticate, inTerminal, launch, tmux } from '../e2e/helpers'
import { config, makeRun } from '../e2e/setup'
import { inPane, paneOf, panes, pick, picker } from '../e2e/tabs'
import { startBridge, type SandboxProof } from './bridge-client'
import { mountViewer, type ViewerCommand } from './viewer'

const label = 'Fixture agent'
const required = (name: string) => {
  const value = process.env[name]
  if (!value) throw new Error(`Missing ${name}. Use the workspace feasibility runner.`)
  return value
}

interface Status {
  url: string
  frameId: string
  targets: string[]
  observedTargets: string[]
  input: string
  trustedInput: boolean[]
  trustedClicks: boolean[]
  hits: [string, string, number][]
  forwarded: string[]
}

test('native pixels, trusted typing and cross-origin link in a real Helmyard agent split', async ({ page }) => {
  const run = await makeRun(() => config(), {
    PATH: required('SPLIT_TEST_PATH'),
    HELMYARD_TMUX_DIR: required('SPLIT_TMUX_DIR'),
  })
  try {
    await page.context().addCookies(run.cookies)
    const { baseURL } = await authenticate(page)
    const agent = await launch('codex', label)
    await inTerminal(page, agent)
    await page.goto(`${baseURL}/sessions/${agent.id}?view=terminal`)
    await expect(page.locator('.xterm')).toBeVisible()
    const agentOutput = () => tmux('capture-pane', '-p', '-t', agent.tmux_session)
    await expect.poll(agentOutput).toContain('fake codex is ready')

    await page.getByRole('button', { name: 'Split', exact: true }).click()
    await page.getByRole('menuitem', { name: 'Something else…' }).click()
    await expect(picker(page)).toBeFocused()
    await pick(page, 'Browser')
    const browser = inPane(page, 'Browser')
    await expect(panes(page)).toHaveCount(2)
    await expect(inPane(page, label).locator('.xterm')).toBeVisible()
    await expect(browser.getByRole('textbox', { name: 'URL', exact: true })).toBeVisible()
    const [left, right] = await Promise.all([paneOf(page, label).boundingBox(), paneOf(page, 'Browser').boundingBox()])
    expect(right!.x).toBeGreaterThanOrEqual(left!.x + left!.width)
    await inPane(page, label).locator('.xterm-screen').click()
    await page.keyboard.type('agent ping')
    await page.keyboard.press('Enter')
    await expect.poll(agentOutput).toContain('fake codex read 10 characters')

    const bridge = startBridge({
      python: required('SPLIT_PYTHON'), entry: required('SPLIT_BRIDGE'), chrome: required('SPLIT_CHROME'),
      scratch: required('SPLIT_PRIVATE_TMP'), checkpoint: required('SPLIT_CHECKPOINT'),
    })
    try {
      const { first, second, target, sandbox } = await bridge.ready
      expect(sandbox).toEqual({ url: first, renderer: expect.any(Number) })
      const fixtureOrigins = [new URL(first).origin, new URL(second).origin]
      expect(fixtureOrigins[0]).not.toBe(fixtureOrigins[1])
      const viewerRequests: string[] = []
      page.context().on('request', (request) => {
        if (fixtureOrigins.includes(new URL(request.url()).origin)) viewerRequests.push(request.url())
      })
      const section = browser.locator('section[data-fill-page]')
      const paneFrame = await (await section.elementHandle())!.ownerFrame()
      expect(paneFrame).not.toBeNull()
      await page.exposeBinding('splitBrowser', ({ frame }, command: ViewerCommand) => {
        if (frame !== paneFrame || new URL(frame.url()).origin !== baseURL || command.kind === undefined) {
          throw new Error('The fixture accepts input only from its Helmyard Browser pane')
        }
        if (!['frame', 'key', 'click'].includes(command.kind)) throw new Error('Unknown viewer command')
        return bridge.request(command)
      })
      await section.evaluate(mountViewer)
      const canvas = browser.locator('#native-fixture-viewer')
      await expect(canvas).toBeVisible()
      await expect(canvas).toHaveAttribute('data-motion-colors', '5')
      console.log('Decoded changing native pixels in the Browser split')

      const status = () => bridge.request<Status>({ kind: 'status' })
      const started = await status()
      expect(started).toMatchObject({ url: first, targets: [target], input: '', trustedClicks: [] })
      const clickAt = async (x: number, y: number) => {
        const box = (await canvas.boundingBox())!
        await canvas.click({ position: { x: x * box.width / 480, y: y * box.height / 300 } })
      }
      const text = 'split input'
      await clickAt(70, 92)
      await page.keyboard.type(text)
      await expect.poll(async () => (await status()).input).toBe(text)
      expect((await status()).trustedInput).toEqual(Array.from(text, () => true))
      await clickAt(65, 146)
      await expect(canvas).toHaveAttribute('data-sample', 'blue')
      expect((await status()).trustedClicks).toEqual([true])
      console.log('Viewer keyboard and pointer produced trusted native input and updated rendered pixels')

      await clickAt(62, 198)
      await expect.poll(async () => (await status()).url).toBe(second)
      await expect(canvas).toHaveAttribute('data-sample', 'green')
      const linkedSandbox = await bridge.request<SandboxProof>({ kind: 'linkedSandbox' })
      expect(linkedSandbox).toEqual({ url: second, renderer: expect.any(Number) })
      await expect(canvas).toHaveAttribute('data-frame-idle', 'true')
      await expect(canvas).toHaveAttribute('data-sample', 'green')
      const committed = await status()
      expect(committed).toMatchObject({ frameId: started.frameId, targets: [target], observedTargets: [target] })
      expect(committed.hits).toEqual([[new URL(first).host, '/', 1], [new URL(second).host, '/linked', 1]])
      expect(committed.forwarded).toEqual(expect.arrayContaining(['/', '/linked']))
      expect(page.context().pages()).toEqual([page])
      expect(viewerRequests).toEqual([])
      expect(page.frames().filter((frame) => fixtureOrigins.includes(new URL(frame.url()).origin))).toEqual([])
      await expect(canvas).not.toHaveAttribute('data-error', /.+/)
      await expect(inPane(page, label).locator('.xterm')).toBeVisible()
      await expect.poll(agentOutput).toContain('fake codex is ready')
      console.log(`Trusted link committed from ${first} to ${second} in the original native page and split`)
    } finally {
      try {
        await page.close()
      } finally {
        await bridge.stop()
      }
    }
  } finally {
    await run.teardown()
  }
})
