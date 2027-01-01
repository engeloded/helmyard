// The bay around the message box of a chat: glow, far hills, shore trees, water and boats. It lies behind
// the box and takes no room of its own. cove.css hides all but glow and water where it is narrow.
import { memo, useId } from 'react'
import { pines } from './geometry'
import { Boat, ink } from './parts'
import { isPlain, usePalette } from './season'

const LEFT_TREES = [[12, 110, 44], [34, 110, 58], [58, 114, 40], [78, 120, 28]]
const RIGHT_TREES = [[868, 122, 30], [904, 118, 40], [922, 112, 54]]
const GLINTS = [[40, 150, 12], [132, 166, 22], [236, 154, 9], [318, 188, 26], [402, 162, 14], [468, 208, 20], [540, 152, 10], [612, 176, 24], [690, 158, 13], [748, 200, 18], [826, 168, 27], [892, 150, 9], [96, 212, 25], [576, 218, 16], [212, 196, 12], [860, 214, 20]]

const snowTips = (trees: number[][]) => trees.map(([x, y, h]) => `M${x} ${y - h}L${x + h * 0.15} ${y - h * 0.63}L${x} ${y - h * 0.7}L${x - h * 0.15} ${y - h * 0.63}Z`).join('')

export const BayShore = memo(function BayShore() {
  const palette = usePalette()
  const id = `bay${useId().replace(/[^\w-]/g, '')}`
  if (isPlain(palette)) return null
  const snow = palette === 'iris'
  return (
    <div aria-hidden="true" data-bay className="bay-shore">
      <div className="bay-water" />
      <svg className="bay-glints">
        <pattern id={`${id}-glints`} width="930" height="90" patternUnits="userSpaceOnUse">
          <g fill={ink('glint')} transform="translate(0 -140)">{GLINTS.map(([x, y, rx]) => <ellipse key={x} cx={x} cy={y} rx={rx} ry={0.6 + (y - 140) / 110} opacity={0.45 - (y - 140) / 300} />)}</g>
        </pattern>
        <rect width="100%" height="100%" fill={`url(#${id}-glints)`} />
      </svg>
      <svg className="bay-far" viewBox="0 50 930 180" preserveAspectRatio="none">
        <path d="M0 140V112C120 92 230 122 360 134C480 140 560 128 690 122C790 116 870 96 930 88V140Z" fill={ink('far')} opacity="0.8" />
      </svg>
      <svg className="bay-left" viewBox="0 50 200 180">
        <path d="M0 141V106C40 102 90 118 170 141Z" fill={ink('near')} />
        <path d={pines(LEFT_TREES)} fill={ink('near')} />
        {snow && <path d={snowTips(LEFT_TREES)} fill="var(--art-snow)" />}
        <Boat at={[60, 176]} size={0.75} snow={snow} />
        <Boat at={[24, 156]} size={0.45} flip snow={snow} />
      </svg>
      <svg className="bay-right" viewBox="730 50 200 180">
        <path d="M740 141C790 134 830 126 868 124C895 120 915 110 930 104V141Z" fill={ink('near')} />
        <path d={pines(RIGHT_TREES)} fill={ink('near')} />
        {snow && <path d={snowTips(RIGHT_TREES)} fill="var(--art-snow)" />}
        <Boat at={[900, 196]} size={0.6} flip snow={snow} />
      </svg>
    </div>
  )
})
