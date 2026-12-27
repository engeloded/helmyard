import { test, expect } from '@playwright/test'
import { authenticate, daemonApi, kill, launch } from './helpers'

// The name a user gives a session, edited in the head of its page.

const labelOf = async (id: string) =>
  (await daemonApi().get<{ session: { label?: string } }>(`/sessions/${id}`)).session.label ?? ''

test('a label typed on the session page is kept, shown in the list, and can be cleared', async ({ page, isMobile }) => {
  const session = await launch('shell')
  const { baseURL } = await authenticate(page)
  await page.goto(`${baseURL}/sessions/${session.id}`)
  // On a phone the name makes way for the terminal, and is edited in a sheet.
  const openName = async () => {
    if (isMobile) await page.getByRole('button', { name: 'Session actions' }).click()
    await page.getByTitle('Click to edit label').click()
  }
  const input = page.getByLabel('Edit session label')

  await openName()
  await input.fill('a draft that is never saved')
  await input.press('Escape')
  await expect(input).toBeHidden()
  expect(await labelOf(session.id)).toBe('')
  if (isMobile) await page.keyboard.press('Escape')

  await openName()
  await input.fill('my own name')
  await input.press('Enter')
  await expect(input).toBeHidden()
  await expect(page.getByTitle('Click to edit label')).toContainText('my own name')
  await expect.poll(() => labelOf(session.id)).toBe('my own name')

  await page.goto(baseURL + '/')
  await expect(page.getByRole('main').getByRole('link', { name: 'Open session my own name' })).toBeVisible()

  await page.goto(`${baseURL}/sessions/${session.id}`)
  await openName()
  await input.fill('')
  await input.press('Enter')
  await expect(input).toBeHidden()
  await expect(page.getByTitle('Click to edit label')).toContainText('session in work')
  await expect.poll(() => labelOf(session.id)).toBe('')
  await kill(session.id)
})
