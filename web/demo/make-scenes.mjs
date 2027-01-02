// Draws the scenes of the website, site/scene/*.svg, from those of the app, and the colours of its themes,
// site/css/themes.css, from index.css. Run it after a change of either: cd web && node demo/make-scenes.mjs
import { readFileSync, writeFileSync } from 'node:fs'
import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer } from 'vite'

const web = new URL('../', import.meta.url)
const site = new URL('../../site/', import.meta.url)
const read = (path) => readFileSync(new URL(path, web), 'utf8')
const SEASONS = ['bay', 'fern', 'lagoon', 'lichen', 'iris']

/** The tokens that a block of a style sheet sets. */
function tokens(css, selector) {
  const from = css.indexOf(`${selector} {`)
  if (from < 0) return {}
  const block = css.slice(css.indexOf('{', from) + 1, css.indexOf('}', from)).replace(/\/\*[\s\S]*?\*\//g, '')
  return Object.fromEntries([...block.matchAll(/(--[\w-]+):\s*([^;]+);/g)].map(([, name, value]) => [name, value.trim()]))
}

const index = read('src/index.css')
const coloursOf = (season, night) => {
  const art = season === 'bay' ? '' : read(`src/components/scene/seasons/${season}.css`)
  const day = { ...tokens(index, '\n    :root'), ...tokens(index, `:root[data-palette='${season}']`), ...tokens(art, `:root[data-palette='${season}']`) }
  if (!night) return day
  return { ...day, ...tokens(index, '\n    .dark'), ...tokens(index, `:root.dark[data-palette='${season}']`), ...tokens(art, `:root.dark[data-palette='${season}']`) }
}

/** The tokens that a text uses, and those that they use. */
function used(text, all, found = {}) {
  for (const [, name] of text.matchAll(/var\((--[\w-]+)/g)) {
    if (name in found || !(name in all)) continue
    found[name] = all[name]
    used(all[name], all, found)
  }
  return found
}

/** The website's names for the colours of a theme. */
const NAMES = {
  bg: 'background', ink: 'foreground', soft: 'muted-foreground', brand: 'primary', 'on-brand': 'primary-foreground', pane: 'card', line: 'border',
  tint: 'accent', glow: 'glow', amber: 'signal', 'amber-pane': 'warning-soft', 'amber-ink': 'warning-foreground', 'amber-line': 'warning-border',
  sky: 'cove-sky', dusk: 'cove-dusk', dawn: 'cove-glow', shallow: 'cove-shallow', water: 'cove-water',
  hull: 'cove-hull', mast: 'cove-mast', sail: 'cove-sail', lamp: 'cove-lamp', glint: 'cove-glint',
}

function themes() {
  const rule = (name, text) => `[data-palette=${name}]{${text}}\n`
  const shores = (name, time) => `--left:url(../scene/${name}-${time}-left.svg);--right:url(../scene/${name}-${time}-right.svg)`
  let [colours, night, asked] = ['', '', '']
  for (const name of SEASONS) {
    const [byDay, byNight] = [coloursOf(name, false), coloursOf(name, true)]
    const value = (all, token) => `hsl(${all[`--${token}`].replace(/var\((--[\w-]+)\)/g, (_, inner) => all[inner])})`
    const pairs = Object.entries(NAMES).map(([to, from]) => `--${to}:light-dark(${value(byDay, from)},${value(byNight, from)})`)
    colours += rule(name, `${pairs.join(';')};${shores(name, 'day')}`)
    night += `:root[data-palette=${name}]:not([data-time=day]){${shores(name, 'night')}}\n`
    asked += `:root[data-palette=${name}][data-time=night]{${shores(name, 'night')}}\n`
  }
  return `/* Made by web/demo/make-scenes.mjs from the themes of the app. Change those, not this. */\n${colours}@media(prefers-color-scheme:dark){\n${night}}\n${asked}`
}

const write = (path, text) => writeFileSync(new URL(path, site), text)

write('css/themes.css', themes())

const vite = await createServer({
  root: web.pathname, configFile: false, logLevel: 'error', appType: 'custom', server: { middlewareMode: true, hmr: false, ws: false, watch: null },
  optimizeDeps: { noDiscovery: true }, resolve: { alias: { '@': new URL('src', web).pathname } },
  plugins: [{ name: 'shores', enforce: 'pre', transform: (code, id) => (id.endsWith('/components/Cove.tsx') ? `${code}\nexport { LeftShore, RightShore }` : null) }],
})
try {
  const { LeftShore, RightShore } = await vite.ssrLoadModule('/src/components/Cove.tsx')
  for (const name of SEASONS) {
    const season = name === 'bay' ? undefined : (await vite.ssrLoadModule(`/src/components/scene/seasons/${name}.tsx`)).default
    for (const night of [false, true]) {
      const all = coloursOf(name, night)
      const save = (part, drawing) => {
        // What shows only by the other time of day, and the lamp, which the page lights itself, are left out.
        const hidden = `.cove-lit,.cove-by-${night ? 'day' : 'night'}{display:none}`
        const svg = renderToStaticMarkup(drawing).replace(/<g class="cove-lit">[\s\S]*?<\/g><\/g>/, '')
        const vars = Object.entries(used(svg, all)).map(([key, value]) => `${key}:${value}`).join(';')
        write(`scene/${name}-${night ? 'night' : 'day'}-${part}.svg`, svg.replace(/<svg([^>]*)>/, `<svg xmlns="http://www.w3.org/2000/svg"$1><style>svg{${vars}}${hidden}</style>`))
      }
      save('left', h(LeftShore, { season }))
      save('right', h(RightShore, { boats: 0, running: 0, season }))
      if (season?.over && night) {
        // One tile of the snow that falls, which the page repeats.
        const flakes = renderToStaticMarkup(season.over).match(/<pattern[^>]*>([\s\S]*)<\/pattern>/)[1].replaceAll('var(--art-snow)', '#fff')
        write('scene/snowfall.svg', `<svg xmlns="http://www.w3.org/2000/svg" width="720" height="470">${flakes}</svg>`)
      }
    }
  }
} finally {
  await vite.close()
}
