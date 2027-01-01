import type { Room } from './open'
import { tabOf, type Workspace } from './state'
import { layOut } from './tree'

/** A pane has to be this large to be split, so that both halves are still of use. */
const LEAST_WIDTH_PX = 560
const LEAST_HEIGHT_PX = 360

export const ANYWHERE: Room = { beside: true, below: true }

/** Where the panes are, or the page before there are any. */
export const stageElement = () => document.querySelector('[data-stage]') ?? document.getElementById('main-content')

/** How a pane may be split where it is. */
export function roomFor(ws: Workspace, pane: number): Room {
  const stage = stageElement()
  const tab = tabOf(ws, pane)
  const box = tab && layOut(tab.tree).panes.find(({ id }) => id === pane)
  if (!stage || !box) return ANYWHERE
  return { beside: (stage.clientWidth * box.w) / 100 >= LEAST_WIDTH_PX, below: (stage.clientHeight * box.h) / 100 >= LEAST_HEIGHT_PX }
}
