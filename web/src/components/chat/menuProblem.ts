/** Why the agent's own menu did not open. Nothing was changed then. */
export const menuProblem = (outcome: 'unopened' | 'typed') =>
  outcome === 'unopened'
    ? 'The menu of the agent did not open, so nothing was changed. Try again, or change it in Terminal.'
    : 'The menu of the agent did not open, so nothing was changed. A command that SessionBay typed may still be in the message box in Terminal. Delete it there.'
