import { Button } from '@/components/ui/button'
import { ChatText } from '@/components/chat/ChatText'
import type { TaskChange, TaskDetail, TaskField } from '@/api/tasks'
import type { SaveTask } from '@/hooks/useTaskChanges'
import { setTo } from '@/lib/tasks/fields'
import { fieldLook } from '@/lib/tasks/look'
import { cn } from '@/lib/utils'
import { useFieldSave } from './TaskFields'

/** A text being written, and what was there when that began. */
export interface TextDraft {
  text: string
  first: string
  change: TaskChange
}

interface Props {
  task: TaskDetail
  field?: TaskField
  save: SaveTask
  draft: TextDraft | null
  onDraft: (draft: TextDraft | null) => void
}

/** The text of the ticket. It has its own Save, since a slip in it is not seen at once. */
export function TaskText({ task, field, save, draft, onDraft }: Props) {
  const { busy, error, run, clear } = useFieldSave(save)
  const canEdit = task.editable.includes('text')
  if (!field && !task.text) return null
  const end = () => {
    clear()
    onDraft(null)
  }
  return (
    <section aria-label={field?.name ?? 'Text'} className="space-y-2">
      <div className="flex min-h-8 items-center justify-between">
        <h3 className="text-sm font-semibold">{field?.name ?? 'Text'}</h3>
        {canEdit && !draft && (
          <Button variant="ghost" size="sm" className="min-tap-44 h-8" onClick={() => onDraft({ text: task.text, first: task.text, change: setTo(task, 'text', '') })}>
            Edit
          </Button>
        )}
      </div>
      {draft ? (
        <div className="space-y-2">
          <textarea
            autoFocus
            aria-label={field?.name ?? 'Text'}
            rows={12}
            className={cn(fieldLook, 'font-mono leading-relaxed')}
            value={draft.text}
            readOnly={busy}
            onChange={(event) => onDraft({ ...draft, text: event.target.value })}
          />
          {error && (
            <p role="alert" className="break-words text-xs text-destructive-text">
              {error}
            </p>
          )}
          <div className="flex justify-end gap-2">
            <Button variant="outline" size="sm" className="min-tap-44" disabled={busy} onClick={end}>
              Cancel
            </Button>
            <Button
              size="sm"
              className="min-tap-44"
              disabled={busy || draft.text === draft.first}
              onClick={async () => {
                if (await run({ ...draft.change, to: draft.text })) end()
              }}
            >
              {busy ? 'Saving…' : 'Save'}
            </Button>
          </div>
        </div>
      ) : task.text ? (
        <ChatText text={task.text} />
      ) : (
        <p className="text-sm text-muted-foreground">Nothing written.</p>
      )}
    </section>
  )
}
