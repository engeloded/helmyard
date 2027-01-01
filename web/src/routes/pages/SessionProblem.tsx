import { useRouter, type ErrorComponentProps } from '@tanstack/react-router'
import { AlertCircle } from 'lucide-react'
import { useEffect } from 'react'
import { Button } from '@/components/ui/button'
import { IN_PANE } from '@/lib/workspace/pane'
import { useSidebarLayout } from '@/lib/view'
import { BackButton } from '../BackButton'

/** SessionProblem stands in the place of a session's page that could not be drawn, such as after an
 *  answer of another server that makes no sense. The rest of the app stays as it is. */
export function SessionProblem({ error }: ErrorComponentProps) {
  const hasSidebar = useSidebarLayout()
  return (
    <>
      {(IN_PANE || hasSidebar) && <BackButton iconOnly />}
      <Problem error={error} title="This session cannot be shown" after="The session itself goes on." />
    </>
  )
}

/** PageProblem is the same for every page that has none of its own. */
export function PageProblem({ error }: ErrorComponentProps) {
  return <Problem error={error} title="This page cannot be shown" after="Your sessions go on." />
}

function Problem({ error, title, after }: { error: unknown; title: string; after: string }) {
  const router = useRouter()
  // The words of the error can have come from another machine, so they are only in the console.
  useEffect(() => console.error('A page failed:', error), [error])
  return (
    <div role="alert" className="mx-auto flex max-w-md flex-col items-center gap-3 px-4 py-16 text-center">
      <AlertCircle aria-hidden="true" className="h-6 w-6 text-destructive-text" />
      <h1 className="text-lg font-semibold">{title}</h1>
      <p className="text-sm text-muted-foreground">Its page met something that it does not understand. {after}</p>
      <div className="flex gap-2">
        <Button onClick={() => void router.invalidate()}>Try again</Button>
        <Button variant="outline" onClick={() => void router.navigate({ to: '/' })}>
          All sessions
        </Button>
      </div>
    </div>
  )
}
