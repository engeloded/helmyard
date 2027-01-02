// Said once when a new season begins for a browser whose theme follows the seasons.
import { useSyncExternalStore } from 'react'
import { Link } from '@tanstack/react-router'
import { X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Tip } from '@/components/ui/tip'
import { dismissSeasonNote, onPalette, seasonNote } from '@/lib/palette'

const SEASON_NAMES: Record<string, string> = { iris: 'Winter', fern: 'Spring', lagoon: 'Summer', lichen: 'Autumn' }

export function SeasonNote() {
  const noted = useSyncExternalStore(onPalette, seasonNote)
  if (!noted || !SEASON_NAMES[noted]) return null
  return (
    <div role="status" data-season-note className="fixed bottom-24 right-3 border border-border bg-card shadow-lg z-40 flex max-w-[calc(100vw-1.5rem)] items-center gap-3 rounded-xl py-1.5 pl-4 pr-1.5 text-sm md:bottom-4 md:right-4">
      <p>
        {SEASON_NAMES[noted]} has arrived in the bay.{' '}
        <Link to="/settings/$section" params={{ section: 'general' }} onClick={dismissSeasonNote} className="font-medium underline underline-offset-4">
          Theme setting
        </Link>
      </p>
      <Tip label="Dismiss" side="top">
        <Button type="button" variant="ghost" size="icon" aria-label="Dismiss" className="min-tap-44 shrink-0" onClick={dismissSeasonNote}>
          <X aria-hidden="true" className="size-4" />
        </Button>
      </Tip>
    </div>
  )
}
