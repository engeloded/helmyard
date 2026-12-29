import { expect, type FrameLocator, type Page } from '@playwright/test'

// What the specs of tabs and split panes look at. A pane is a page of the app in a frame.

export const tabBar = (page: Page) => page.locator('[data-tab-bar]')
export const tabs = (page: Page) => page.getByRole('list', { name: 'Tabs' }).getByRole('listitem')
/** The panes on the screen, in the order in which they were made. */
export const panes = (page: Page) => page.locator('[data-pane]:visible')
export const paneOf = (page: Page, name: string) => page.locator(`[data-pane][aria-label="${name}"]:visible`)
export const inPane = (page: Page, name: string): FrameLocator => paneOf(page, name).frameLocator('iframe')
export const picker = (page: Page) => page.getByRole('combobox', { name: 'Search sessions and pages' })
export const sidebar = (page: Page) => page.getByRole('complementary', { name: 'Sidebar' })

export const expectFocused = (page: Page, name: string) => expect(page.locator('[data-pane][data-focused]')).toHaveAttribute('aria-label', name)

/** Goes to the element that has the keyboard, through the frames. */
export const inTerminalOf = (page: Page, name: string) =>
  expect.poll(() =>
    page.evaluate((label) => {
      const frame = document.activeElement
      if (!(frame instanceof HTMLIFrameElement) || frame.closest('[data-pane]')?.getAttribute('aria-label') !== label) return 'not in the pane'
      return frame.contentDocument?.activeElement?.closest('[data-terminal]') ? 'terminal' : 'elsewhere in the pane'
    }, name),
  ).toBe('terminal')

/** Picks an entry in the new pane by its name. */
export async function pick(page: Page, name: string) {
  await expect(picker(page)).toBeFocused()
  await picker(page).fill(name)
  await expect(page.getByRole('option').first()).toContainText(new RegExp(name, 'i'))
  await page.keyboard.press('Enter')
}

export const box = async (page: Page, name: string) => (await paneOf(page, name).boundingBox())!
