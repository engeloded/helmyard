// The choices of the config file in words.

const WORDS: Record<string, string> = {
  claude: 'Claude Code',
  yolo: 'Never ask',
  with_parent: 'With their session',
  resume: 'Resume',
  continue: 'Resume and go on',
  ask: 'Ask',
  default: 'Normal',
  off: 'Off',
  parent_session: 'Session that started it',
}

export function wordOf(choice: string): string {
  if (WORDS[choice]) return WORDS[choice]
  const words = choice.replaceAll('_', ' ')
  return words && words[0].toUpperCase() + words.slice(1)
}
