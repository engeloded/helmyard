/** A text of a source. What stands between backticks in it is a command. */
export const WithCommands = ({ text = '' }: { text?: string }) =>
  text.split('`').map((part, i) => (i % 2 ? <code key={i} className="break-words font-mono">{part}</code> : part))
