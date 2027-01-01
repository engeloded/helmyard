// Writes internal/api/editor_colors.json: the VS Code colours of the editor, taken from the design
// tokens in src/index.css and src/regions.css, and the terminal's own in terminalTheme.ts. Run it after one of them changes:
// npm run editor-theme
import { readFileSync, writeFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { terminalLook } from '../src/components/advanced/terminalTheme.ts'
import { hslToRgb, paletteNames, parseScopedTokens } from './contrast-floor-lint.mjs'

const here = (path) => fileURLToPath(new URL(path, import.meta.url))
export const outFile = here('../../internal/api/editor_colors.json')

/** VS Code colour -> design token, or [token, opacity] for what lies over text. What is not here keeps
 *  the colour of VS Code's own theme: its syntax, its git and test marks, its errors. */
const COLORS = {
  foreground: '--foreground',
  focusBorder: '--ring',
  errorForeground: '--destructive-text',
  descriptionForeground: '--muted-foreground',
  'textLink.foreground': '--primary',
  'textLink.activeForeground': '--primary',
  'button.background': '--primary',
  'button.foreground': '--primary-foreground',
  'button.border': '--primary',
  'button.hoverBackground': ['--primary', 0.88],
  'button.secondaryBackground': '--secondary',
  'button.secondaryForeground': '--secondary-foreground',
  'button.secondaryHoverBackground': '--accent',
  'button.secondaryBorder': '--border',
  'extensionButton.prominentBackground': '--primary',
  'extensionButton.prominentForeground': '--primary-foreground',
  'extensionButton.prominentHoverBackground': ['--primary', 0.88],
  'icon.foreground': '--muted-foreground',
  disabledForeground: ['--muted-foreground', 0.6],
  'widget.border': '--border',
  'textBlockQuote.background': '--muted',
  'textBlockQuote.border': '--border',
  'textCodeBlock.background': '--muted',
  'textPreformat.background': '--muted',
  'textPreformat.foreground': '--foreground',
  'textSeparator.foreground': '--border',
  'checkbox.background': '--card',
  'checkbox.border': '--input',
  'checkbox.foreground': '--foreground',
  'scrollbarSlider.background': ['--muted-foreground', 0.2],
  'scrollbarSlider.hoverBackground': ['--muted-foreground', 0.4],
  'scrollbarSlider.activeBackground': ['--muted-foreground', 0.5],
  'minimapSlider.background': ['--muted-foreground', 0.2],
  'minimapSlider.hoverBackground': ['--muted-foreground', 0.4],
  'minimapSlider.activeBackground': ['--muted-foreground', 0.5],
  'badge.background': '--primary',
  'badge.foreground': '--primary-foreground',
  'activityBarBadge.background': '--primary',
  'activityBarBadge.foreground': '--primary-foreground',
  'progressBar.background': '--primary',
  'editor.background': '--card',
  'editor.foreground': '--foreground',
  'editorGutter.background': '--card',
  'editorLineNumber.foreground': '--muted-foreground',
  'editorLineNumber.activeForeground': '--foreground',
  'editor.lineHighlightBackground': '--muted',
  'editor.selectionBackground': ['--primary', 0.25],
  'editor.inactiveSelectionBackground': ['--primary', 0.14],
  'editor.selectionHighlightBackground': ['--primary', 0.14],
  'editor.wordHighlightBackground': ['--primary', 0.14],
  'editor.wordHighlightStrongBackground': ['--primary', 0.2],
  'editor.findMatchBackground': ['--primary', 0.34],
  'editor.findMatchHighlightBackground': ['--primary', 0.18],
  'editor.findMatchBorder': '--primary',
  'editorBracketMatch.background': ['--primary', 0.2],
  'editorBracketMatch.border': '--border',
  'editorCursor.foreground': '--foreground',
  'editorLink.activeForeground': '--primary',
  'editorIndentGuide.background1': '--border',
  'editorIndentGuide.activeBackground1': '--input',
  'editorStickyScroll.background': '--card',
  'editorStickyScroll.border': '--border',
  'editorStickyScrollHover.background': '--muted',
  'editorOverviewRuler.border': '--border',
  'editorOverviewRuler.findMatchForeground': ['--primary', 0.6],
  'editorSuggestWidget.background': '--popover',
  'editorSuggestWidget.foreground': '--popover-foreground',
  'editorSuggestWidget.border': '--border',
  'editorSuggestWidget.selectedBackground': '--accent',
  'editorSuggestWidget.highlightForeground': '--primary',
  'editorSuggestWidget.focusOutline': '--ring',
  'editorHoverWidget.background': '--popover',
  'editorHoverWidget.border': '--border',
  'editorWidget.foreground': '--popover-foreground',
  'peekView.border': '--border',
  'peekViewEditor.background': '--card',
  'peekViewEditor.matchHighlightBackground': ['--primary', 0.2],
  'peekViewResult.background': '--background',
  'peekViewResult.matchHighlightBackground': ['--primary', 0.2],
  'peekViewResult.selectionBackground': '--accent',
  'peekViewResult.selectionForeground': '--accent-foreground',
  'peekViewTitle.background': '--muted',
  'editorWidget.background': '--popover',
  'editorWidget.border': '--border',
  'editorGroup.border': '--border',
  'editorGroupHeader.tabsBackground': '--bar-1',
  'editorGroupHeader.connectedTabsBackground': '--bar-1',
  'editorGroupHeader.tabsBorder': '--border',
  'tab.activeBackground': '--card',
  'tab.activeForeground': '--foreground',
  'tab.activeBorderTop': '--primary',
  'tab.inactiveBackground': '--bar-1',
  'tab.inactiveForeground': '--muted-foreground',
  'tab.border': '--border',
  'tab.lastPinnedBorder': '--border',
  'tab.activeBorder': '--card',
  'tab.hoverBackground': '--muted',
  'tab.hoverForeground': '--foreground',
  'tab.unfocusedActiveBackground': '--card',
  'tab.unfocusedActiveForeground': '--muted-foreground',
  'tab.unfocusedInactiveBackground': '--bar-1',
  'tab.unfocusedInactiveForeground': '--muted-foreground',
  'titleBar.activeBackground': '--bar-1',
  'titleBar.activeForeground': '--foreground',
  'titleBar.inactiveBackground': '--bar-1',
  'titleBar.inactiveForeground': '--muted-foreground',
  'titleBar.border': '--border',
  'activityBar.background': '--side-2',
  'activityBar.foreground': '--foreground',
  'activityBar.inactiveForeground': '--muted-foreground',
  'activityBar.activeBorder': '--primary',
  'activityBar.border': '--border',
  'activityBar.activeBackground': '--own',
  'activityBar.activeFocusBorder': '--ring',
  'activityBarTop.activeBorder': '--primary',
  'activityBarTop.foreground': '--foreground',
  'activityBarTop.inactiveForeground': '--muted-foreground',
  'sideBar.background': '--side-2',
  'sideBar.foreground': '--foreground',
  'sideBar.border': '--border',
  'sideBarTitle.foreground': '--foreground',
  'sideBarSectionHeader.background': '--side-2',
  'sideBarSectionHeader.foreground': '--foreground',
  'sideBarSectionHeader.border': '--border',
  'auxiliaryBar.background': '--side-2',
  'auxiliaryBar.border': '--border',
  'statusBar.background': '--side-3',
  'statusBar.foreground': '--muted-foreground',
  'statusBar.border': '--border',
  'statusBar.inactiveBackground': '--side-3',
  'statusBar.noFolderBackground': '--side-3',
  'statusBar.noFolderForeground': '--muted-foreground',
  'statusBar.debuggingBackground': '--primary',
  'statusBar.debuggingForeground': '--primary-foreground',
  'statusBar.focusBorder': '--ring',
  'statusBarItem.hoverBackground': '--accent',
  'statusBarItem.activeBackground': '--accent',
  'statusBarItem.focusBorder': '--ring',
  'statusBarItem.prominentHoverBackground': ['--primary', 0.88],
  'statusBarItem.remoteHoverBackground': ['--primary', 0.88],
  'statusBarItem.prominentBackground': '--primary',
  'statusBarItem.prominentForeground': '--primary-foreground',
  'statusBarItem.remoteBackground': '--primary',
  'statusBarItem.remoteForeground': '--primary-foreground',
  'modernUI.shellBackground': '--background',
  'modernUI.inactiveShellBackground': '--background',
  'modernSideBar.background': '--side-2',
  'modernActivityBar.background': '--side-2',
  'commandCenter.background': '--card',
  'commandCenter.border': '--border',
  'commandCenter.foreground': '--foreground',
  'commandCenter.activeForeground': '--foreground',
  'commandCenter.activeBackground': '--muted',
  'commandCenter.activeBorder': '--input',
  'breadcrumb.background': '--card',
  'breadcrumb.foreground': '--muted-foreground',
  'breadcrumb.focusForeground': '--foreground',
  'breadcrumb.activeSelectionForeground': '--foreground',
  'breadcrumbPicker.background': '--popover',
  'banner.background': '--muted',
  'banner.foreground': '--foreground',
  'banner.iconForeground': '--primary',
  'panel.background': '--card',
  'panel.border': '--border',
  'panelTitle.activeBorder': '--primary',
  'panelTitle.activeForeground': '--foreground',
  'panelTitle.inactiveForeground': '--muted-foreground',
  'panelSection.border': '--border',
  'panelSectionHeader.border': '--border',
  'terminal.border': '--border',
  'list.activeSelectionBackground': '--own',
  'list.activeSelectionForeground': '--foreground',
  'list.inactiveSelectionBackground': ['--primary', 0.14],
  'list.inactiveSelectionForeground': '--foreground',
  'list.focusBackground': '--own',
  'list.focusForeground': '--foreground',
  'list.focusOutline': '--ring',
  'list.dropBackground': ['--primary', 0.14],
  'list.hoverBackground': ['--primary', 0.08],
  'list.hoverForeground': '--foreground',
  'list.highlightForeground': '--primary',
  'input.background': '--card',
  'input.foreground': '--foreground',
  'input.border': '--input',
  'input.placeholderForeground': '--muted-foreground',
  'inputOption.activeBackground': '--accent',
  'inputOption.activeForeground': '--accent-foreground',
  'inputOption.activeBorder': '--ring',
  'dropdown.foreground': '--popover-foreground',
  'dropdown.listBackground': '--popover',
  'dropdown.background': '--popover',
  'dropdown.border': '--input',
  'quickInput.background': '--popover',
  'quickInput.foreground': '--popover-foreground',
  'quickInputTitle.background': '--popover',
  'quickInputList.focusBackground': '--own',
  'quickInputList.focusForeground': '--foreground',
  'quickInputList.focusIconForeground': '--foreground',
  'quickInputList.focusHighlightForeground': '--primary',
  'pickerGroup.border': '--border',
  'pickerGroup.foreground': '--muted-foreground',
  'menubar.selectionBackground': '--accent',
  'menubar.selectionForeground': '--accent-foreground',
  'menu.selectionBorder': '--accent',
  'menu.separatorBackground': '--border',
  'menu.background': '--popover',
  'menu.foreground': '--popover-foreground',
  'menu.border': '--border',
  'menu.selectionBackground': '--accent',
  'menu.selectionForeground': '--accent-foreground',
  'notifications.background': '--popover',
  'notifications.foreground': '--popover-foreground',
  'notifications.border': '--border',
  'notificationCenter.border': '--border',
  'notificationCenterHeader.background': '--muted',
  'notificationCenterHeader.foreground': '--foreground',
  'notificationToast.border': '--border',
  'notificationLink.foreground': '--primary',
  'notificationsInfoIcon.foreground': '--primary',
  'surface.background': '--card',
  'surface.foreground': '--foreground',
  'surface.border': '--border',
  'activityWarningBadge.foreground': '--primary-foreground',
  'activityWarningBadge.background': '--primary',
  'statusBarItem.warningHoverForeground': '--accent-foreground',
  'statusBarItem.warningHoverBackground': '--accent',
  'statusBarItem.warningForeground': '--secondary-foreground',
  'statusBarItem.warningBackground': '--secondary',
}

/** What xterm shows for the 16 colours where the app names none, as at night (its ThemeService). */
const XTERM = {
  black: '#2e3436', red: '#cc0000', green: '#4e9a06', yellow: '#c4a000',
  blue: '#3465a4', magenta: '#75507b', cyan: '#06989a', white: '#d3d7cf',
  brightBlack: '#555753', brightRed: '#ef2929', brightGreen: '#8ae234', brightYellow: '#fce94f',
  brightBlue: '#729fcf', brightMagenta: '#ad7fa8', brightCyan: '#34e2e2', brightWhite: '#eeeeec',
}

const byte = (value) => Math.round(value).toString(16).padStart(2, '0')

/** rgba(...) as VS Code takes it. */
function hexOfRgba(rgba) {
  const [r, g, b, a] = rgba.match(/[\d.]+/g).map(Number)
  return `#${[r, g, b, a * 255].map(byte).join('')}`
}

/** The terminal in the editor has the colours of the app's own. */
function terminalColors(isDay, palette) {
  const { theme } = terminalLook(isDay, palette)
  return {
    'terminal.background': theme.background,
    'terminal.foreground': theme.foreground,
    'terminal.selectionBackground': hexOfRgba(theme.selectionBackground),
    'terminalCursor.foreground': theme.cursor,
    'terminalCursor.background': theme.background,
    ...Object.fromEntries(Object.entries(XTERM).map(([name, usual]) => [`terminal.ansi${name[0].toUpperCase()}${name.slice(1)}`, theme[name] ?? usual])),
  }
}

/** The region colours of one palette and mode (src/regions.css): the app's sidebar, bar and own messages. */
export function regionColors(css, palette, mode) {
  const rule = `:root${mode === 'dark' ? '\\.dark' : ''}\\[data-palette='${palette}'\\]\\s*\\{([^}]*)\\}`
  const body = css.match(new RegExp(rule))?.[1] ?? ''
  return Object.fromEntries([...body.matchAll(/(--[a-z0-9-]+):\s*(#[0-9a-f]{6})\b/gi)].map(([, name, value]) => [name, value.toLowerCase()]))
}

/** By day the code stands on white: VS Code's own syntax colours are made for it, and some are under the
 *  contrast floor on a tinted card. */
const DAY_CODE = Object.fromEntries(
  ['editor.background', 'editorGutter.background', 'editorStickyScroll.background', 'breadcrumb.background', 'peekViewEditor.background', 'tab.activeBackground', 'tab.activeBorder', 'tab.unfocusedActiveBackground'].map((name) => [name, '#ffffff']),
)

/** By night it stands on the shade that code has in the chat. */
const nightCode = (css, palette) => Object.fromEntries(Object.keys(DAY_CODE).map((name) => [name, regionColors(css, palette, 'dark')['--code']]))

/** VS Code takes hex colours only. */
export const hex = (hsl) => `#${hslToRgb(hsl).map((c) => byte(c * 255)).join('')}`

/** The colours by palette and mode. */
export function editorColors(
  css = readFileSync(here('../src/index.css'), 'utf8'),
  regions = readFileSync(here('../src/regions.css'), 'utf8'),
) {
  const colors = (values) =>
    Object.fromEntries(Object.entries(COLORS).map(([color, use]) => {
      const [token, opacity] = [use].flat()
      if (!values[token]) throw new Error(`the stylesheets have no ${token}`)
      const value = typeof values[token] === 'string' ? values[token] : hex(values[token])
      return [color, value + (opacity === undefined ? '' : byte(opacity * 255))]
    }))
  return Object.fromEntries(paletteNames(css).map((palette) => {
    const { root, dark } = parseScopedTokens(css, palette)
    return [palette, {
      light: { ...colors({ ...root, ...regionColors(regions, palette, 'light') }), ...DAY_CODE, ...terminalColors(true, palette) },
      dark: { ...colors({ ...dark, ...regionColors(regions, palette, 'dark') }), ...nightCode(regions, palette), ...terminalColors(false, palette) },
    }]
  }))
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  writeFileSync(outFile, `${JSON.stringify(editorColors(), null, 2)}\n`)
}
