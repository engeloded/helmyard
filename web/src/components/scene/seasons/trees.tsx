// The broad trees, bushes and reeds of spring and autumn.
import { ellipse, many, round, type Chance } from '../geometry'

/** Dark, middle and light. */
export type Shades = readonly [string, string, string]

const dots = (random: Chance, x: number, y: number, rx: number, ry: number, count: number, r: number) =>
  many(count, () => {
    const [turn, far] = [random.between(0, 6.283), Math.sqrt(random.next())]
    return ellipse(x + Math.cos(turn) * far * rx, y + Math.sin(turn) * far * ry, random.between(r * 0.6, r * 1.25))
  }).join('')

const LOBES = [[-0.52, -0.58, 0.46], [0.52, -0.6, 0.48], [0, -0.8, 0.56], [-0.2, -0.56, 0.4], [0.24, -0.52, 0.36]]

/** A trunk, its limbs, and a crown of lobes, shaded below and lit above. */
export function tree(random: Chance, x: number, y: number, h: number, [dark, mid, light]: Shades, trunk: string, full = 1) {
  const w = h * 0.5
  const at = (dx: number) => round(x + h * dx)
  const up = (dy: number) => round(y - h * dy)
  return (
    <g key={x}>
      <path d={`M${at(-0.045)} ${y + 2}Q${at(-0.005)} ${up(0.25)} ${at(-0.015)} ${up(0.5)}H${at(0.025)}Q${at(0.02)} ${up(0.2)} ${at(0.07)} ${y + 2}Z`} fill={trunk} />
      <path d={`M${x} ${up(0.34)}L${round(x - w * 0.5)} ${up(0.62)}M${x + 1} ${up(0.42)}L${round(x + w * 0.5)} ${up(0.68)}`} stroke={trunk} strokeWidth={round(h * 0.025)} fill="none" strokeLinecap="round" />
      {LOBES.map(([dx, dy, size]) => {
        const [cx, cy, r] = [x + dx * w, y + dy * h, w * size]
        return (
          <g key={dx}>
            <path d={ellipse(cx, cy + r * 0.12, r * 0.86, r * 0.7) + dots(random, cx, cy + r * 0.15, r, r * 0.8, Math.round(11 * full), h * 0.045)} fill={dark} />
            <path d={dots(random, cx - r * 0.06, cy - r * 0.08, r * 0.86, r * 0.66, Math.round(15 * full), h * 0.04)} fill={mid} />
            <path d={dots(random, cx - r * 0.18, cy - r * 0.3, r * 0.62, r * 0.42, Math.round(9 * full), h * 0.032)} fill={light} />
          </g>
        )
      })}
    </g>
  )
}

export function bush(random: Chance, x: number, y: number, r: number, [dark, mid, light]: Shades) {
  return (
    <g key={x}>
      <path d={dots(random, x, y - r * 0.4, r * 1.4, r * 0.6, 14, r * 0.35)} fill={dark} />
      <path d={dots(random, x, y - r * 0.65, r, r * 0.45, 12, r * 0.25)} fill={mid} />
      <path d={dots(random, x - r * 0.2, y - r * 0.8, r * 0.6, r * 0.3, 7, r * 0.18)} fill={light} />
    </g>
  )
}

export function reeds(random: Chance, x: number, y: number, count: number) {
  let [stalks, heads] = ['', '']
  for (let i = 0; i < count; i++) {
    const [from, h, lean] = [x + random.between(-26, 26), random.between(20, 48), random.between(-12, 12)]
    stalks += `M${round(from)} ${round(y + random.between(0, 6))}Q${round(from + lean * 0.2)} ${round(y - h * 0.6)} ${round(from + lean)} ${round(y - h)}`
    if (i % 4 === 0) heads += `M${round(from + lean * 0.82)} ${round(y - h * 0.9)}l${round(lean * 0.08)} -8`
  }
  return (
    <g key={x} fill="none" strokeLinecap="round">
      <path d={stalks} stroke="var(--art-reed)" strokeWidth="1.5" />
      <path d={heads} stroke="var(--art-reed-head)" strokeWidth="4" />
    </g>
  )
}
