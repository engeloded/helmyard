// Winter: snow in the air and on everything, ice floes, and an aurora at night.
import './iris.css'
import { chance, ellipse, HORIZON as H, many, round } from '../geometry'
import { SNOW } from '../parts'
import type { SeasonArt } from '../season'

const random = chance(4127)

/** The three layers of snow on a pine: where each begins and ends, and how wide it is. */
const LAYERS = [[1, 0.66, 0.13], [0.64, 0.36, 0.19], [0.36, 0.08, 0.25]]

function snowPines(trees: number[][]) {
  let [body, snow, shade] = ['', '', '']
  for (const [x, y, h] of [...trees].sort((a, b) => a[1] - b[1])) {
    body += `M${round(x)} ${round(y - h)}L${round(x + h * 0.17)} ${round(y - h * 0.58)}H${round(x + h * 0.09)}L${round(x + h * 0.25)} ${round(y - h * 0.26)}H${round(x + h * 0.12)}L${round(x + h * 0.3)} ${y + 2}H${round(x - h * 0.3)}L${round(x - h * 0.12)} ${round(y - h * 0.26)}H${round(x - h * 0.25)}L${round(x - h * 0.09)} ${round(y - h * 0.58)}H${round(x - h * 0.17)}Z`
    for (const [top, foot, w] of LAYERS) {
      const [ty, by] = [y - h * top, y - h * foot]
      const s = h * w
      snow += `M${round(x)} ${round(ty)}L${round(x + s)} ${round(by)}q${round(-s * 0.25)} ${round(-h * 0.07)} ${round(-s * 0.5)} 0q${round(-s * 0.25)} ${round(h * 0.08)} ${round(-s * 0.55)} ${round(h * 0.01)}q${round(-s * 0.35)} ${round(-h * 0.09)} ${round(-s * 0.95)} ${round(-h * 0.01)}Z`
      shade += `M${round(x)} ${round(ty)}L${round(x + s)} ${round(by)}l${round(-s * 0.45)} ${round(-h * 0.02)}Z`
    }
  }
  return (
    <>
      <path d={body} fill="var(--art-pine)" />
      <path d={snow} fill={SNOW} />
      <path d={shade} fill="var(--art-snow-shade)" opacity="0.55" />
    </>
  )
}

function floes(at: number[][]) {
  const shapes = at.map(([x, y, w]) => {
    const h = w * 0.16
    const edge = [[-1, 0], [-0.68, -0.9], [-0.12, -0.6], [0.4, -1], [1, -0.15], [0.7, 0.7], [0.05, 1], [-0.62, 0.75]]
    return `M${edge.map(([px, py]) => `${round(x + px * w * random.between(0.85, 1.1))} ${round(y + py * h * random.between(0.8, 1.2))}`).join('L')}Z`
  }).join('')
  return (
    <>
      <path d={shapes} transform="translate(0 4)" fill="var(--art-snow-shade)" opacity="0.85" />
      <path d={shapes} fill={SNOW} />
    </>
  )
}

const drift = (paths: string[]) => <g fill={SNOW} style={{ opacity: 'var(--art-drift)' }}>{paths.map((d) => <path key={d} d={d} />)}</g>
const ridge = (d: string) => <path d={d} fill="none" stroke={SNOW} strokeWidth="5" strokeLinecap="round" style={{ opacity: 'var(--art-drift)' }} />

/** A curtain of the aurora: soft upright lights along a wave. Soft by their gradient, with no blur. */
function curtain(gradient: string, from: number, to: number, y: number, wave: number, tall: number, phase: number) {
  return many(Math.ceil((to - from) / 14), (i) => {
    const t = (i * 14) / (to - from)
    const foot = y + Math.sin(t * 6 + phase) * wave
    const h = tall * (0.55 + 0.45 * Math.sin(t * 3.14)) * random.between(0.65, 1.25)
    return <ellipse key={i} cx={from + i * 14} cy={round(foot - h / 2)} rx={round(random.between(12, 24))} ry={round(h / 2)} fill={`url(#${gradient})`} opacity={round(random.between(0.35, 0.8) * Math.max(0.15, Math.sin(0.15 + t * 2.85)))} />
  })
}

const light = (id: string, colour: string) => (
  <radialGradient id={id} cy="0.7" fy="0.82" r="0.6">
    <stop offset="0" stopColor={colour} stopOpacity="0.55" />
    <stop offset="1" stopColor={colour} stopOpacity="0" />
  </radialGradient>
)

const flakes = (count: number, from: number, to: number, opacity: number) =>
  <path d={many(count, () => ellipse(random.between(0, 720), random.between(0, 470), random.between(from, to))).join('')} opacity={opacity} />

const art: SeasonArt = {
  ownPines: true,
  snow: true,
  left: {
    sky: (
      <g className="cove-by-night">
        <defs>{light('cove-aurora-violet', 'var(--art-aurora-violet)')}</defs>
        {curtain('cove-aurora-violet', 90, 620, 110, 16, 90, 4)}
      </g>
    ),
    land: (
      <>
        {ridge('M4 152C164 165 254 178 366 204C484 224 574 222 664 240')}
        {drift([
          'M0 120C4 110 60 106 104 108C174 112 224 146 290 164C354 180 404 192 454 214C504 234 544 246 590 260C534 258 502 240 450 238C404 236 374 206 318 206C254 206 222 166 166 162C104 156 24 140 0 150Z',
          'M0 262V250C64 236 200 262 272 254C340 248 374 258 446 254C504 250 548 256 590 262Z',
        ])}
        {snowPines([[262, 190, 30], [283, 197, 40], [306, 204, 28], [330, 212, 34], [352, 220, 24], [384, 230, 20], [150, H - 18, 66], [188, H - 6, 48], [118, H - 4, 56], [232, H - 2, 36]])}
      </>
    ),
    water: floes([[174, H + 34, 52], [286, H + 58, 30], [404, H + 22, 22], [534, H + 66, 44], [664, H + 36, 18], [354, H + 92, 36], [224, H + 88, 20], [744, H + 82, 58]]),
  },
  right: {
    sky: (
      <g className="cove-by-night">
        <defs>{light('cove-aurora-teal', 'var(--art-aurora-teal)')}{light('cove-aurora-plum', 'var(--art-aurora-violet)')}</defs>
        {curtain('cove-aurora-teal', 80, 900, 150, 26, 130, 1)}
        {curtain('cove-aurora-plum', 220, 860, 182, 30, 118, 2.6)}
      </g>
    ),
    land: (
      <>
        {ridge('M290 232C400 222 470 206 580 200C690 192 790 170 900 150')}
        {drift([
          'M506 260C530 246 556 234 590 231C640 228 668 220 704 203C770 178 820 164 900 132V168C862 172 838 194 792 196C748 198 734 228 682 230C640 232 622 248 584 248C552 248 532 258 506 260Z',
          'M506 262C560 250 604 258 664 252C724 246 770 258 830 250C858 246 884 252 900 248V262Z',
        ])}
        {snowPines([[712, 196, 40], [735, 188, 52], [757, 181, 37], [792, 169, 47], [818, 160, 58], [846, 150, 43], [878, H - 14, 140], [816, H - 6, 104], [772, H - 2, 66], [520, H - 2, 54]])}
      </>
    ),
    water: floes([[500, H + 24, 26], [640, H + 70, 40], [804, H + 46, 62], [870, H + 90, 48], [590, H + 98, 28]]),
  },
  over: (
    <svg className="cove-air">
      <pattern id="cove-snowfall" width="720" height="470" patternUnits="userSpaceOnUse">
        <g fill={SNOW}>
          {flakes(90, 0.8, 2, 0.75)}
          {flakes(20, 2.2, 3.4, 0.7)}
          {flakes(7, 5, 8, 0.25)}
        </g>
      </pattern>
      <rect width="100%" height="100%" fill="url(#cove-snowfall)" />
    </svg>
  ),
}

export default art
