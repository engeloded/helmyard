// The small scene beside the sidebar's menu: the lighthouse, with its lamp lit while something needs the
// user. It is there on every page but the Overview, whose large scene has its own.
import { memo, useId } from 'react'
import { useWorkspaceState } from '@/lib/workspace/store'
import { currentTab, isSplit } from '@/lib/workspace/state'
import { leavesOf } from '@/lib/workspace/tree'
import { pines } from './geometry'
import { Boat, ink, Lamp, Lighthouse } from './parts'
import { isPlain, usePalette } from './season'

const GLINTS = [[52, 135, 9], [96, 137, 14], [150, 134, 7], [70, 142, 6], [124, 143, 11], [172, 141, 8], [58, 149, 13], [108, 150, 7], [146, 148, 14], [88, 155, 9], [180, 153, 6]]
const TREES = [[171, 113, 30], [184, 108, 40]]

/** Whether a page in sight is the Overview. With panes, that may be another one than the address says. */
export function useOverviewInSight(pathname: string): boolean {
  const ws = useWorkspaceState()
  if (pathname === '/') return true
  return isSplit(ws) && leavesOf(currentTab(ws).tree).some((pane) => ws.panes[pane].href === '/')
}

export const NavArt = memo(function NavArt({ lit }: { lit: boolean }) {
  const palette = usePalette()
  const id = `nav${useId().replace(/[^\w-]/g, '')}`
  if (isPlain(palette)) return null
  return (
    <div aria-hidden="true" data-nav-art data-lit={lit || undefined} className="nav-art">
      <svg viewBox="0 14 190 146" preserveAspectRatio="xMaxYMax meet">
        <defs>
          <radialGradient id={`${id}-sky`} cx="0.72" cy="0.8" r="0.72">
            <stop offset="0" stopColor="var(--bay-glow)" stopOpacity="0.75" />
            <stop offset="1" stopColor="var(--bay-glow)" stopOpacity="0" />
          </radialGradient>
          <linearGradient id={`${id}-fade`}>
            <stop offset="0.1" stopColor="white" stopOpacity="0" />
            <stop offset="0.55" stopColor="white" />
          </linearGradient>
          <linearGradient id={`${id}-foot`} x1="0" y1="0" x2="0" y2="1">
            <stop offset="0.82" stopColor="white" />
            <stop offset="1" stopColor="white" stopOpacity="0" />
          </linearGradient>
          <mask id={`${id}-side`}>
            <rect width="190" height="160" fill={`url(#${id}-fade)`} />
          </mask>
          <mask id={`${id}-down`}>
            <rect width="190" height="160" fill={`url(#${id}-foot)`} />
          </mask>
        </defs>
        <g mask={`url(#${id}-down)`}>
          <g mask={`url(#${id}-side)`}>
            <rect width="190" height="130" fill={`url(#${id}-sky)`} />
            <path d="M0 130C60 112 120 112 190 98V130Z" fill={ink('far')} />
            <rect y="130" width="190" height="30" fill={ink('shallow')} />
            <g fill={ink('glint')} opacity="0.4">{GLINTS.map(([x, y, rx]) => <ellipse key={x} cx={x} cy={y} rx={rx} ry="0.8" />)}</g>
            <path d="M78 131C104 122 128 118 150 117C168 114 180 108 190 102V131Z" fill={ink('near')} />
            <path d={pines(TREES)} fill={ink('near')} />
            <g className="cove-snow">{TREES.map(([x, y, h]) => <path key={x} d={`M${x} ${y - h}L${x + h * 0.15} ${y - h * 0.63}L${x} ${y - h * 0.7}L${x - h * 0.15} ${y - h * 0.63}Z`} />)}</g>
            <Boat at={[86, 140]} size={0.45} />
          </g>
          <g transform="translate(-456 -103) scale(1 0.96)">
            <Lighthouse />
            <g className="cove-lit"><Lamp halo={`${id}-halo`} radius={34} /></g>
          </g>
        </g>
      </svg>
    </div>
  )
})
