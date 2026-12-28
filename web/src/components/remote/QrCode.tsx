/** The squares of light around it, without which many cameras do not find the code. */
const EDGE = 4

/** One path of all dark squares, a run of them at a time. */
function pathOf(squares: string[]): string {
  return squares
    .map((row, y) => Array.from(row.matchAll(/1+/g), (run) => `M${run.index + EDGE} ${y + EDGE}h${run[0].length}v1h-${run[0].length}z`).join(''))
    .join('')
}

/** The QR code that the daemon made, always dark on light. */
export function QrCode({ squares, label }: { squares: string[]; label: string }) {
  const size = squares.length + 2 * EDGE
  return (
    <svg role="img" aria-label={label} viewBox={`0 0 ${size} ${size}`} shapeRendering="crispEdges" className="qr-code mx-auto aspect-square w-full max-w-64 shrink-0 rounded-lg sm:mx-0 sm:w-56">
      <path fill="currentColor" d={pathOf(squares)} />
    </svg>
  )
}
