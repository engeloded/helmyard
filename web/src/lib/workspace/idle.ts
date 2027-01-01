import { COMMANDS, type Command } from './shortcuts'
import { focusPane, hasMany, isSplit, stepPane, tabOf, type Workspace } from './state'

/** Whether a command would change nothing. Its key is then not taken from the page. */
function isIdle(ws: Workspace, pane: number, command: Command): boolean {
  const tab = /^tab (\d)$/.exec(command)?.[1]
  if (tab) return !isSplit(ws) || !ws.tabs[Number(tab) - 1]
  switch (command) {
    case 'reopen':
      return ws.closed.length === 0
    case 'close':
    case 'close ended':
      return !isSplit(ws)
    case 'enlarge':
    case 'to a new tab': {
      const own = tabOf(ws, pane)
      return !own || !hasMany(own)
    }
    case 'next tab':
    case 'previous tab':
      return ws.tabs.length < 2
    case 'left':
    case 'right':
    case 'up':
    case 'down':
    case 'next':
    case 'previous': {
      const here = focusPane(ws, pane)
      return stepPane(here, command) === here
    }
    default:
      return false
  }
}

export const idleCommands = (ws: Workspace, pane: number): Command[] => COMMANDS.filter((command) => isIdle(ws, pane, command))
