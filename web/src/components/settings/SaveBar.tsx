import { Button } from '@/components/ui/button'
import { titleOf, type SectionId } from '@/lib/config/sections'

interface Props {
  changed: SectionId[]
  /** Whether the config file changes. The agents' own files need no restart, and show what they become first. */
  hasConfig: boolean
  canApply: boolean
  disabled: boolean
  /** A save is under way: what it writes cannot be dropped any more. */
  busy: boolean
  saving: boolean
  onDiscard: () => void
  onSave: (apply: boolean) => void
}

/** The one bar for the changes of all sections. */
export function SaveBar({ changed, hasConfig, canApply, disabled, busy, saving, onDiscard, onSave }: Props) {
  const applies = hasConfig && canApply
  const label = !hasConfig ? 'Review and save' : applies ? 'Save and apply' : 'Save'
  return (
    <div className="dock dock-floating sticky top-0 z-20 flex flex-wrap items-center justify-end gap-2 rounded-[1.875rem] p-1.5 pl-5 text-sm">
      <p role="status" className="min-w-0 flex-1 basis-32 leading-tight">
        <span className="block">Unsaved changes</span>
        <span className="block truncate text-xs text-muted-foreground">in {changed.map(titleOf).join(', ')}</span>
      </p>
      <Button variant="ghost" onClick={onDiscard} disabled={busy}>
        {changed.length > 1 ? 'Discard all' : 'Discard'}
      </Button>
      {applies && (
        <Button variant="outline" onClick={() => onSave(false)} disabled={disabled}>
          Save only
        </Button>
      )}
      <Button onClick={() => onSave(applies)} disabled={disabled}>
        {saving ? 'Saving…' : label}
      </Button>
    </div>
  )
}
