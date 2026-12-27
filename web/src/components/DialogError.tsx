/** Why the action of a dialog failed, or nothing. */
export function DialogError({ title, error }: { title: string; error: string | null }) {
  if (!error) return null
  return (
    <p role="alert" className="break-words rounded-md border border-destructive/50 bg-destructive/10 px-3 py-2 text-sm text-destructive-text">
      {title}: {error}
    </p>
  )
}
