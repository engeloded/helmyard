import type { ReactNode } from 'react'
import { Alert } from '@/components/ui/alert'

/** What could not be read, with a way to try once more. */
export const Failed = ({ children, onAgain }: { children: ReactNode; onAgain: () => void }) => (
  <Alert>
    {children}{' '}
    <button type="button" className="min-tap-44 underline underline-offset-2" onClick={onAgain}>
      Try again
    </button>
  </Alert>
)
