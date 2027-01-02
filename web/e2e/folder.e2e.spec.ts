import { test, expect } from '@playwright/test'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { authenticate, loadState } from './helpers'

test('a folder of the New session dialog is browsed to', async ({ page }) => {
  const root = path.join(loadState().root, 'browse')
  fs.mkdirSync(path.join(root, 'outer', 'inner'), { recursive: true })
  await authenticate(page)
  await page.getByRole('button', { name: 'New session' }).click()
  const dialog = page.getByRole('dialog', { name: 'New session' })
  const folder = dialog.getByLabel('Folder', { exact: true })
  if ((await folder.getAttribute('inputmode')) === 'none') {
    // On a phone the list fills the screen, and a typed path is taken with its row.
    await folder.click()
    const sheet = page.getByRole('dialog', { name: 'Folders' })
    await sheet.getByLabel('Search folders').fill(path.join(root, 'ou'))
    await sheet.getByRole('option', { name: /^outer/ }).click()
    await expect(sheet).toBeHidden()
    await expect(folder).toHaveValue(path.join(root, 'outer'))
    await folder.fill(root)
  } else {
    // A typed path lists the real folders, and Tab completes it.
    await folder.fill(path.join(root, 'ou'))
    await expect(dialog.getByRole('option', { name: /^outer/ })).toBeVisible()
    await folder.press('Tab')
    await expect(folder).toHaveValue(path.join(root, 'outer') + '/')
    await folder.press('Escape')
    await expect(dialog).toBeVisible()
    await folder.fill(root)
    await folder.press('Escape')
  }
  await dialog.getByRole('button', { name: 'Browse' }).click()
  const picker = page.getByRole('dialog', { name: 'Choose a folder' })
  await picker.getByRole('button', { name: 'outer' }).click()
  await picker.getByRole('button', { name: 'inner' }).click()
  await expect(picker.getByText('No folders in here.')).toBeVisible()
  await picker.getByRole('button', { name: 'Use this folder' }).click()
  await expect(picker).toBeHidden()
  await expect(dialog.getByLabel('Folder', { exact: true })).toHaveValue(path.join(root, 'outer', 'inner'))
})
