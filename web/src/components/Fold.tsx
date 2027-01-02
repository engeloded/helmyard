import { useEffect, useState, type ReactNode } from 'react'
import { ChevronDown, ChevronRight } from 'lucide-react'
import { Button } from '@/components/ui/button'

interface FoldProps {
  label: string
  /** Names what is inside that the user has to see, "" for nothing. The fold is open while
   *  there is something, and a change opens one the user closed. */
  reveal?: string
  children: () => ReactNode
}

/** Fold is a list that starts closed. */
export function Fold({ label, reveal = '', children }: FoldProps) {
  const [toggled, setToggled] = useState<boolean | null>(null)
  useEffect(() => {
    if (reveal) setToggled(null)
  }, [reveal])
  const open = toggled ?? reveal !== ''
  const Chevron = open ? ChevronDown : ChevronRight
  return (
    <div>
      <Button
        size="sm"
        variant="ghost"
        className="min-tap-44 h-7 px-2 text-xs text-muted-foreground"
        aria-expanded={open}
        onClick={() => setToggled(!open)}
      >
        {/* One line of text, so that the button stands on its words in a row and not on the arrow. */}
        <span>
          <Chevron className="mr-1 inline h-3 w-3 align-[-0.125em]" />
          {label}
        </span>
      </Button>
      {open && children()}
    </div>
  )
}
