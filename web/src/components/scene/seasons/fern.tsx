// Spring: trees in blossom, petals on the water, reeds, and fireflies by night.
import './fern.css'
import { byColour, chance, ellipse, HORIZON as H, leaf, many, pines } from '../geometry'
import type { SeasonArt } from '../season'
import { bush, reeds, tree, type Shades } from './trees'

const random = chance(1207)
const BLOOM: Shades[] = [['var(--art-rose-0)', 'var(--art-rose-1)', 'var(--art-rose-2)'], ['var(--art-white-0)', 'var(--art-white-1)', 'var(--art-white-2)']]
const GREEN: Shades = ['var(--art-green-0)', 'var(--art-green-1)', 'var(--art-green-2)']
const PETALS = ['var(--art-petal-0)', 'var(--art-petal-1)', 'var(--art-petal-2)']

const blossom = (trees: number[][]) => trees.map(([x, y, h, full], i) => tree(random, x, y, h, BLOOM[i % 2], 'var(--art-trunk)', full))
const bushes = (xs: number[]) => xs.map((x) => bush(random, x, H + 2, random.between(13, 21), GREEN))

const petals = (from: number, to: number, count: number) =>
  byColour(count, PETALS, random, () => {
    const y = H + 6 + Math.pow(random.next(), 1.4) * 140
    return leaf(random.between(from, to), y, random.between(0.45, 1) * (1 + (y - H) / 260), random.between(-25, 25))
  }).map(({ colour, d }) => <path key={colour} d={d} fill={colour} opacity="0.8" />)

const drifting = (from: number, to: number, count: number) =>
  byColour(count, PETALS, random, () => leaf(random.between(from, to), random.between(30, H - 10), random.between(0.5, 0.95), random.between(0, 180)))
    .map(({ colour, d }) => <path key={colour} d={d} fill={colour} opacity="0.85" />)

const fireflies = (from: number, to: number, count: number) => {
  const at = many(count, () => [random.between(from, to), random.between(H - 86, H + 70)])
  return (
    <g className="cove-by-night" fill="var(--art-fly)">
      <path opacity="0.18" d={at.map(([x, y]) => ellipse(x, y, random.between(5, 9))).join('')} />
      <path d={at.map(([x, y]) => ellipse(x, y, random.between(1.1, 2.1))).join('')} />
    </g>
  )
}

const art: SeasonArt = {
  left: {
    land: (
      <>
        <path d="M0 150C160 140 260 180 370 200C400 214 440 240 500 260H0Z" fill="var(--art-shoulder)" opacity="0.6" />
        <path d={pines([[262, 190, 34], [283, 197, 44], [306, 204, 31], [330, 212, 38], [352, 220, 26], [384, 230, 22]])} fill="var(--art-pine)" />
        {blossom([[164, H - 6, 80], [254, H - 4, 70], [422, H - 2, 66]])}
        {bushes([124, 212, 309, 366, 484])}
      </>
    ),
    water: <>{petals(104, 524, 90)}{reeds(random, 132, H + 104, 30)}{reeds(random, 556, H + 50, 10)}</>,
    air: <>{drifting(380, 760, 8)}{fireflies(104, 544, 20)}</>,
  },
  right: {
    land: (
      <>
        <path d="M560 260C650 240 720 238 800 214C840 202 870 200 900 196V260Z" fill="var(--art-shoulder)" opacity="0.8" />
        <path d={pines([[712, 196, 36], [735, 188, 46], [757, 181, 33], [792, 169, 42], [818, 160, 52], [846, 150, 38]])} fill="var(--art-pine)" />
        {blossom([[838, H - 14, 168, 1.6], [732, H - 8, 112], [508, H - 3, 70]])}
        {bushes([540, 690, 750, 810, 880])}
      </>
    ),
    water: <>{petals(460, 900, 100)}{reeds(random, 866, H + 92, 34)}{reeds(random, 570, H + 62, 14)}</>,
    air: <>{drifting(260, 860, 14)}{fireflies(380, 880, 24)}</>,
  },
}

export default art
