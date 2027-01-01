// Shapes of the scenes as path strings. Many dots or leaves of one colour are one path, which keeps the
// page small. What is scattered comes from a fixed seed, so that a scene looks the same at every visit.

/** Where the water begins, in the drawings. cove.css puts this line on --cove-horizon. */
export const HORIZON = 260

export const round = (n: number) => Math.round(n * 10) / 10

/** A repeatable source of chance. */
export function chance(seed: number) {
  let state = seed
  const next = () => (state = (state * 16807) % 2147483647) / 2147483647
  return {
    next,
    between: (from: number, to: number) => from + next() * (to - from),
    pick: <T>(list: readonly T[]) => list[Math.floor(next() * list.length)],
  }
}

export type Chance = ReturnType<typeof chance>

export const many = <T>(count: number, make: (i: number) => T): T[] => Array.from({ length: count }, (_, i) => make(i))

/** A pine, from its foot. */
export function pine(x: number, y: number, h: number) {
  const at = (dx: number) => round(x + h * dx)
  const up = (dy: number) => round(y - h * dy)
  return `M${round(x)} ${up(1)}L${at(0.17)} ${up(0.58)}H${at(0.09)}L${at(0.25)} ${up(0.26)}H${at(0.12)}L${at(0.3)} ${round(y + 2)}H${at(-0.3)}L${at(-0.12)} ${up(0.26)}H${at(-0.25)}L${at(-0.09)} ${up(0.58)}H${at(-0.17)}Z`
}

export const pines = (trees: readonly (readonly number[])[]) => trees.map(([x, y, h]) => pine(x, y, h)).join('')

export function ellipse(x: number, y: number, rx: number, ry: number = rx) {
  const [r, s] = [round(rx), round(ry)]
  return `M${round(x - rx)} ${round(y)}a${r} ${s} 0 1 0 ${round(rx * 2)} 0a${r} ${s} 0 1 0 ${round(-rx * 2)} 0Z`
}

/** A leaf or a petal, turned. */
export function leaf(x: number, y: number, size: number, degrees: number) {
  const turn = (degrees * Math.PI) / 180
  const point = (u: number, v: number) => {
    const [a, b] = [u * size, v * size * 0.72]
    return `${round(x + a * Math.cos(turn) - b * Math.sin(turn))} ${round(y + a * Math.sin(turn) + b * Math.cos(turn))}`
  }
  return `M${point(-6, 0)}Q${point(-2, -4.5)} ${point(6, 0)}Q${point(-2, 4.5)} ${point(-6, 0)}Z`
}

/** Places sorted into a path for each of the colours. */
export function byColour(count: number, colours: readonly string[], random: Chance, shape: (i: number) => string) {
  const paths = colours.map(() => '')
  for (let i = 0; i < count; i++) paths[Math.floor(random.next() * colours.length)] += shape(i)
  return colours.map((colour, i) => ({ colour, d: paths[i] }))
}
