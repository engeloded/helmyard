/** A command to run in a terminal, all of it in sight: it wraps, and what a user selects of it is
 *  still one line. */
export function CommandBox({ command }: { command: string }) {
  return <pre className="whitespace-pre-wrap rounded bg-muted p-3 font-mono text-sm text-foreground [overflow-wrap:anywhere]">{command}</pre>
}
