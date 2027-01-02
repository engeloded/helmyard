// Summer: a low sun by day and a large moon by night with its path on the water, sand, palms and a parasol.
import './lagoon.css'
import { chance, ellipse, HORIZON as H, many, round } from '../geometry'
import type { SeasonArt } from '../season'

const random = chance(2311)
/** Where the sun or the moon stands, from the right edge of the drawing. */
const SUN = 400

function palm(x: number, y: number, h: number, lean: number) {
  const [tx, ty] = [x + lean, y - h]
  const fronds = [[-0.52, 0.14], [-0.42, -0.18], [-0.14, -0.32], [0.2, -0.3], [0.46, -0.12], [0.5, 0.2], [-0.28, 0.3], [0.28, 0.34]]
  return (
    <g key={x}>
      <path d={`M${round(x - h * 0.045)} ${y + 3}Q${round(x + lean * 0.1)} ${round(y - h * 0.6)} ${tx - 2} ${ty}L${tx + 3} ${ty + 1}Q${round(x + lean * 0.35 + h * 0.06)} ${round(y - h * 0.55)} ${round(x + h * 0.06)} ${y + 3}Z`} fill="var(--art-palm-trunk)" />
      {fronds.map(([dx, dy], i) => {
        const [mx, my] = [round(tx + dx * h * 0.5), round(ty + dy * h * 0.5 - h * 0.22)]
        return <path key={dx} d={`M${tx} ${ty}Q${mx} ${my} ${round(tx + dx * h)} ${round(ty + dy * h)}Q${mx} ${round(my + h * 0.15)} ${tx} ${ty + 3}Z`} fill={i % 2 ? 'var(--art-frond-light)' : 'var(--art-frond)'} />
      })}
      <path d={ellipse(tx - 3, ty + 4, h * 0.03) + ellipse(tx + 4, ty + 5, h * 0.03)} fill="var(--art-palm-trunk)" />
    </g>
  )
}

function parasol(x: number, y: number, size: number) {
  const ribs = [-34, -22, -8, 8, 22, 34]
  return (
    <g transform={`translate(${x} ${y}) scale(${size}) rotate(-8)`}>
      <path d="M0 0V-46" stroke="var(--art-palm-trunk)" strokeWidth="2.5" />
      {ribs.slice(0, 5).map((from, i) => (
        <path key={from} d={`M0 -60Q${round(from * 0.9)} -56 ${from} -40Q${(from + ribs[i + 1]) / 2} -46 ${ribs[i + 1]} -40Q${round(ribs[i + 1] * 0.9)} -56 0 -60Z`} fill={i % 2 ? 'var(--art-shade-b)' : 'var(--art-shade-a)'} />
      ))}
      <circle cy="-61" r="2.5" fill="var(--art-palm-trunk)" />
    </g>
  )
}

const cloud = (x: number, y: number, size: number) => <path transform={`translate(${x} ${y}) scale(${size})`} d="M-50 8Q-46 -4 -30 -2Q-24 -20 -2 -18Q14 -16 18 -4Q34 -10 46 8Z" />

const path = many(40, (i) => {
  const t = i / 40
  const half = 12 + t * 70
  return ellipse(SUN + random.between(-half, half) * 0.55, H + 3 + t * 150, random.between(0.25, 0.75) * half, 1.1 + t * 1.5)
}).join('')

const art: SeasonArt = {
  left: {
    water: (
      <>
        <path d={`M0 ${H - 10}C160 ${H - 4} 300 ${H} 404 ${H + 8}C474 ${H + 12} 504 ${H + 20} 434 ${H + 27}C304 ${H + 36} 204 ${H + 56} 0 ${H + 78}Z`} fill="var(--art-sand)" />
        <path d={`M0 ${H + 78}C204 ${H + 56} 304 ${H + 36} 434 ${H + 27}`} stroke="var(--art-surf)" strokeWidth="3" fill="none" />
        {palm(174, H + 16, 90, 30)}
        {palm(134, H + 28, 66, -14)}
        {parasol(318, H + 20, 0.7)}
      </>
    ),
  },
  right: {
    sky: (
      <g className="cove-sun">
        <defs>
          <radialGradient id="cove-sunlight">
            <stop offset="0" stopColor="var(--art-sunlight)" stopOpacity="0.9" />
            <stop offset="0.45" stopColor="var(--art-sunlight)" stopOpacity="0.3" />
            <stop offset="1" stopColor="var(--art-sunlight)" stopOpacity="0" />
          </radialGradient>
        </defs>
        <g className="cove-by-night">
          <circle cx={SUN} cy="92" r="150" fill="url(#cove-sunlight)" opacity="0.5" />
          <circle cx={SUN} cy="92" r="42" fill="var(--art-sun)" />
          <path d={ellipse(SUN - 13, 82, 9) + ellipse(SUN + 12, 103, 12) + ellipse(SUN + 16, 75, 5) + ellipse(SUN - 20, 108, 6)} fill="var(--art-crater)" />
        </g>
        <g className="cove-by-day">
          <circle cx={SUN} cy={H - 52} r="180" fill="url(#cove-sunlight)" />
          <circle cx={SUN} cy={H - 52} r="54" fill="var(--art-sun)" />
        </g>
        <g className="cove-by-day" fill="var(--art-cloud)">{cloud(690, 66, 1.1)}{cloud(250, 48, 0.7)}</g>
      </g>
    ),
    water: (
      <>
        <path className="cove-sunpath" d={path} fill="var(--art-sunpath)" opacity="0.65" />
        <path d={`M900 ${H - 16}C818 ${H - 2} 700 ${H} 570 ${H + 7}C490 ${H + 14} 530 ${H + 24} 630 ${H + 30}C750 ${H + 38} 830 ${H + 60} 900 ${H + 80}Z`} fill="var(--art-sand)" />
        <path d={`M900 ${H + 80}C830 ${H + 60} 750 ${H + 38} 630 ${H + 30}`} stroke="var(--art-surf)" strokeWidth="3" fill="none" />
        {palm(844, H + 14, 190, -62)}
        {palm(876, H + 30, 124, 16)}
        {parasol(710, H + 30, 1.05)}
        <path d={`M654 ${H + 38}l34 -5 6 8 -34 5z`} fill="var(--art-shade-a)" />
      </>
    ),
  },
}

export default art
