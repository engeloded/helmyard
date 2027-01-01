// What each agent does with Ctrl and a key, as the web app's counterpart of internal/harness.
// The phone's input offers these by name; the terminal knows nothing of them.

import type { SessionHarness } from '@/api/types'

export interface NamedShortcut {
  /** The letter that goes with Ctrl. */
  letter: string
  name: string
}

interface HarnessKeys {
  shortcuts: readonly NamedShortcut[]
  /** Bytes at which the program quits when its prompt is empty and it does not work. */
  quitsOn: readonly string[]
}

const named = (letter: string, name = ''): NamedShortcut => ({ letter, name })

export const HARNESS_KEYS: Record<SessionHarness, HarnessKeys> = {
  claude: {
    shortcuts: [named('C', 'Interrupt'), named('O', 'Details'), named('B', 'Background'), named('R', 'History'), named('J', 'New line')],
    quitsOn: [],
  },
  codex: {
    shortcuts: [named('C', 'Interrupt'), named('T', 'Transcript'), named('O', 'Copy answer'), named('J', 'New line')],
    quitsOn: ['\x03', '\x04'],
  },
  shell: { shortcuts: ['C', 'D', 'Z', 'R', 'L'].map((letter) => named(letter)), quitsOn: [] },
}
