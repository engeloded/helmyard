import { Alert } from '@/components/ui/alert'

/** Why the action of a dialog failed, or nothing. */
export function DialogError({ title, error }: { title: string; error: string | null }) {
  if (!error) return null
  return (
    <Alert size="compact">
      {title}: {error}
    </Alert>
  )
}
