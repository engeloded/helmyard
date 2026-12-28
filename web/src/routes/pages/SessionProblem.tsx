import { useRouter, type ErrorComponentProps } from '@tanstack/react-router'
import { AlertCircle } from 'lucide-react'
import { useEffect } from 'react'
import { Button } from '@/components/ui/button'

/** SessionProblem stands in the place of a session's page that could not be drawn, such as after an
 *  answer of another server that makes no sense. The rest of the app stays as it is. */
export function SessionProblem({ error }: ErrorComponentProps) {
  const router = useRouter()
  // The words of the error can have come from another machine, so they are only in the console.
  useEffect(() => console.error('The page of a session failed:', error), [error])
  return (
    <div role="alert" className="mx-auto flex max-w-md flex-col items-center gap-3 px-4 py-16 text-center">
      <AlertCircle aria-hidden="true" className="h-6 w-6 text-destructive-text" />
      <h1 className="text-lg font-semibold">This session cannot be shown</h1>
      <p className="text-sm text-muted-foreground">Its page met something that it does not understand. The session itself goes on.</p>
      <div className="flex gap-2">
        <Button onClick={() => void router.invalidate()}>Try again</Button>
        <Button variant="outline" onClick={() => void router.navigate({ to: '/' })}>
          All sessions
        </Button>
      </div>
    </div>
  )
}
