import { readFileSync } from 'node:fs'
import { expect, it } from 'vitest'
import { editorColors, outFile } from '../../scripts/editor-theme.mjs'
import { terminalLook } from '../components/advanced/terminalTheme'
import { PALETTES, type Palette } from '../lib/palette'

it('gives the editor and the browser bars the colours of the design tokens (if not: npm run editor-theme)', () => {
  const colors = editorColors()
  expect(JSON.parse(readFileSync(outFile, 'utf8'))).toEqual(colors)
  const backgrounds = Object.entries(colors).map(([palette, modes]) => [
    palette,
    { dark: modes.dark['sideBar.background'], light: modes.light['sideBar.background'] },
  ])
  expect(Object.fromEntries(backgrounds)).toEqual(PALETTES)
  for (const [palette, modes] of Object.entries(colors)) {
    for (const [mode, all] of Object.entries(modes)) {
      const { theme } = terminalLook(mode === 'light', palette as Palette)
      expect([all['terminal.background'], all['terminal.foreground']]).toEqual([theme!.background, theme!.foreground])
      // What stands beside each other has one look.
      expect(new Set(['activityBar.background', 'sideBar.background', 'titleBar.activeBackground', 'statusBar.background', 'statusBar.inactiveBackground', 'tab.inactiveBackground'].map((name) => all[name])).size).toBe(1)
      for (const color of Object.values(all)) expect(color).toMatch(/^#([0-9a-f]{6}|[0-9a-f]{8})$/)
    }
  }
})
