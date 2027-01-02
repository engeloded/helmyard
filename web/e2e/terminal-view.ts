import type { Page } from '@playwright/test'

/** Which view a mouse gets in this run. A touch screen gets tmux's in every run. */
export const OWN_VIEW = process.env.SESSIONBAY_E2E_VIEW !== 'tmux'

/** The names, in the own view's menu, of what tmux's view has as buttons of its toolbar. */
const IN_MENU: Record<string, string | RegExp> = {
  'Make terminal text larger': 'Larger text',
  'Reset terminal text size': /^Reset text size/,
  'Reconnect terminal': 'Reconnect terminal',
  'Clear terminal output': 'Clear terminal output',
  'Pause terminal output': 'Pause terminal output',
  'Resume terminal output': 'Resume terminal output',
}

/** Presses a tool of the terminal, `times` times. */
export async function useTool(page: Page, name: string, times = 1): Promise<void> {
  for (let i = 0; i < times; i++) {
    if (OWN_VIEW && IN_MENU[name]) {
      await page.getByRole('button', { name: 'More terminal actions' }).click()
      await page.getByRole('menuitem', { name: IN_MENU[name] }).click()
    } else {
      await page.getByRole('button', { name }).click()
    }
  }
}

/** Waits until the terminal shows the program: tmux's view takes the mouse for every program,
 *  the own view only for one that asked for it, and a shell does not. */
export async function waitForTerminal(page: Page): Promise<void> {
  await page.waitForFunction((own) => {
    const term = (window as any).__sessionbayXterm
    if (term.modes.mouseTrackingMode !== 'none') return true
    const buffer = term.buffer.active
    return own && Boolean(document.querySelector('[data-view="own"]')) &&
      Array.from({ length: buffer.length }, (_, i) => buffer.getLine(i).translateToString(true)).some((line) => line.includes('$'))
  }, OWN_VIEW)
}

/** After a selection by mouse: tmux's view has copied it already, the own view copies when asked. */
export async function copyMarked(page: Page): Promise<void> {
  if (OWN_VIEW) await page.keyboard.press('Control+c')
}
