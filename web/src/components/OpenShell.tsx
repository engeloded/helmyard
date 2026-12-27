import { useState } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { SquareTerminal } from 'lucide-react'
import { launchSession } from '@/api/client'
import { APIError } from '@/api/types'
import { LaunchDialog, type ShellStart } from '@/components/LaunchDialog'
import { Button } from '@/components/ui/button'
import { errorMessage } from '@/lib/errorMessage'
import { useShell } from '@/routes/shellContext'

/** OpenShell opens a shell with one click where the folder is known. With several folders to choose
 *  from, it asks. On another server it takes the first: the dialog knows only the folders here. */
export function OpenShell({ folders, place, server = '', ...where }: { folders: string[]; place: string; server?: string } & Omit<ShellStart, 'cwd'>) {
  const navigate = useNavigate()
  const { toast } = useShell()
  const [starting, setStarting] = useState(false)
  const [asking, setAsking] = useState(false)
  const several = server === '' && new Set(folders).size > 1

  const open = async () => {
    if (several) return setAsking(true)
    setStarting(true)
    try {
      const { session } = await launchSession({ shell: true, cwd: folders[0], ...where }, server)
      void navigate({ to: '/sessions/$sessionId', params: { sessionId: session.id } })
    } catch (error) {
      toast({ title: 'The shell did not start', description: errorMessage(error), variant: 'destructive' })
      const left = error instanceof APIError && error.body.session_id
      if (left) void navigate({ to: '/sessions/$sessionId', params: { sessionId: left } })
    } finally {
      setStarting(false)
    }
  }

  return (
    <>
      <Button
        size="sm"
        variant="ghost"
        className="min-tap-44 h-7 gap-1.5 px-2 text-xs"
        aria-label={`Open a shell in ${place}`}
        title={several ? 'Open a shell in one of these folders' : `Open a shell in ${folders[0]}`}
        disabled={starting || folders.length === 0}
        onClick={() => void open()}
      >
        <SquareTerminal aria-hidden="true" className="h-4 w-4" />
        Shell
      </Button>
      {asking && <LaunchDialog shell={{ cwd: folders[0], ...where }} onClose={() => setAsking(false)} />}
    </>
  )
}
