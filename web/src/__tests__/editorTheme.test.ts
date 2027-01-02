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
    { dark: modes.dark['modernUI.shellBackground'], light: modes.light['modernUI.shellBackground'] },
  ])
  expect(Object.fromEntries(backgrounds)).toEqual(PALETTES)
  for (const [palette, modes] of Object.entries(colors)) {
    for (const [mode, all] of Object.entries(modes)) {
      const { theme } = terminalLook(mode === 'light', palette as Palette)
      expect([all['terminal.background'], all['terminal.foreground']]).toEqual([theme!.background, theme!.foreground])
      // What stands beside each other has one look.
      const same = (...names: string[]) => expect(new Set(names.map((name) => all[name])).size).toBe(1)
      same('activityBar.background', 'sideBar.background', 'auxiliaryBar.background', 'modernSideBar.background')
      same('titleBar.activeBackground', 'editorGroupHeader.tabsBackground', 'tab.inactiveBackground')
      same('statusBar.background', 'statusBar.inactiveBackground', 'statusBar.noFolderBackground')
      for (const color of Object.values(all)) expect(color).toMatch(/^#([0-9a-f]{6}|[0-9a-f]{8})$/)
    }
  }
})

// VS Code's own syntax colours are not in this repository: these are the usual ones of its light and dark
// themes, as a stand-in for what stands on the code area.
const SYNTAX = {
  light: ['#0000ff', '#008000', '#a31515', '#098658', '#267f99', '#795e26', '#001080', '#af00db'],
  dark: ['#569cd6', '#6a9955', '#ce9178', '#b5cea8', '#4ec9b0', '#dcdcaa', '#9cdcfe', '#c586c0'],
}

const luminance = (color: string) => {
  const [r, g, b] = [1, 3, 5].map((at) => parseInt(color.slice(at, at + 2), 16) / 255).map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4))
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}
const contrast = (a: string, b: string) => (Math.max(luminance(a), luminance(b)) + 0.05) / (Math.min(luminance(a), luminance(b)) + 0.05)

it('keeps the code area, its text and what is selected in a list readable', () => {
  for (const [palette, modes] of Object.entries(editorColors())) {
    for (const mode of ['light', 'dark'] as const) {
      const all = modes[mode]
      const where = `${palette} ${mode}`
      for (const color of SYNTAX[mode]) expect(contrast(color, all['editor.background']), `${where} ${color}`).toBeGreaterThanOrEqual(4.5)
      expect(contrast(all.foreground, all['list.activeSelectionBackground']), where).toBeGreaterThanOrEqual(7)
      for (const bar of ['sideBar.background', 'statusBar.background', 'titleBar.activeBackground']) {
        expect(contrast(all['statusBar.foreground'], all[bar]), `${where} ${bar}`).toBeGreaterThanOrEqual(4.5)
      }
    }
  }
})
