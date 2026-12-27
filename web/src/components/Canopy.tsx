/** A leaf that points up from its stem, one half in the light. */
function Leaf({ at: [x, y], turn, size, opacity }: { at: [number, number]; turn: number; size: number; opacity: number }) {
  return (
    <g transform={`translate(${x} ${y}) rotate(${turn}) scale(${size})`} opacity={opacity}>
      <path d="M0 0C-70 -60 -80 -190 0 -300C80 -190 70 -60 0 0Z" fill="hsl(var(--leaf-1))" />
      <path d="M0 0C10 -90 8 -200 0 -300C80 -190 70 -60 0 0Z" fill="hsl(var(--leaf-2))" />
    </g>
  )
}

/** The leaves in the corners behind the app. They go into an element with the class atmosphere, which
 *  has the light. */
export function Canopy() {
  return (
    <svg
      viewBox="0 0 1200 800"
      preserveAspectRatio="xMaxYMin slice"
      aria-hidden="true"
      className="canopy-leaves pointer-events-none absolute inset-0 -z-[1] h-full w-full"
    >
      <Leaf at={[1230, -30]} turn={-118} size={1.25} opacity={0.8} />
      <Leaf at={[1250, 60]} turn={-88} size={1.35} opacity={0.6} />
      <Leaf at={[1150, -60]} turn={-150} size={1.1} opacity={0.7} />
      <Leaf at={[-40, 860]} turn={38} size={1.3} opacity={0.7} />
      <Leaf at={[-60, 800]} turn={70} size={1.1} opacity={0.55} />
    </svg>
  )
}
