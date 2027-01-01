// Writes the PNG icons of public/icons from design/icon.svg. Run it after a change of that drawing:
// npm run icons. It needs Playwright's Chromium.
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { chromium } from '@playwright/test'

const here = (path) => fileURLToPath(new URL(path, import.meta.url))
const drawing = readFileSync(here('../design/icon.svg'), 'utf8')
// A launcher may cut a maskable icon down to a circle of 80%: the scene fills it, and the boat stays inside.
const maskable = drawing.replace('<g id="boat"', '<g id="boat" transform="translate(256 256) scale(0.78) translate(-256 -256)"')
if (maskable === drawing) throw new Error('icons: design/icon.svg has no group "boat"')

const browser = await chromium.launch()
const page = await browser.newPage()
for (const [name, svg, radius] of [['icon', drawing, '22%'], ['maskable', maskable, '0']]) {
  for (const size of [192, 512]) {
    await page.setViewportSize({ width: size, height: size })
    await page.setContent(`<style>body{margin:0}svg{display:block;width:${size}px;height:${size}px;border-radius:${radius}}</style>${svg}`)
    await page.screenshot({ path: here(`../public/icons/${name}-${size}.png`), omitBackground: true })
  }
}
await browser.close()
