import { useEffect, useRef, useState } from 'react'
import { Pencil } from 'lucide-react'
import { Input } from '@/components/ui/input'
import { updateSessionLabel } from '@/api/client'
import type { Session } from '@/api/types'
import type { ToastFn } from '@/routes/shellContext'
import { errorMessage } from '@/lib/errorMessage'
import { isShell } from '@/lib/sessionKind'
import { sessionLabel } from '@/lib/sessionName'
import { useCoarsePointer } from '@/lib/useCoarsePointer'
import { cn } from '@/lib/utils'

/** On a phone the name has a line of its own, equally high while it is edited: a rename must not
 *  move the terminal below it, which would resize the agent. */
const NAME_LINE = 'min-tap-44 w-full md:w-auto'

// EditableSessionLabel is the header's click-to-edit surface for the
// user-editable free-text label. Displays the precedence-resolved value
// (sessionLabel: label||name||id) as a clickable button; a
// click swaps it for a shadcn Input. Enter saves (PATCH via
// updateSessionLabel, optimistic value shown immediately, then reconciled by
// the caller's refetch — onUpdated bumps SessionDetailPage's refreshKey, the
// same idiom Resume/Kill already use, and the next WS-derived snapshot);
// Escape (or blur) cancels and discards the draft; an empty submit clears the
// override (the daemon treats "" as "unset — fall back to name", validated
// server-side).
export function EditableSessionLabel({
  session,
  sessionFetchGeneration,
  sessionLandedGeneration,
  onUpdated,
  toast,
}: {
  session: Session
  sessionFetchGeneration: number
  sessionLandedGeneration: number
  onUpdated: () => void
  toast: ToastFn
}) {
  const isTouch = useCoarsePointer()
  const [editing, setEditing] = useState(false)
  const [draft, setDraft] = useState('')
  const [saving, setSaving] = useState(false)
  // optimistic holds the RAW label value just PATCHed via save() —
  // kept separately from the (possibly stale) `session` prop so BOTH the
  // display AND a reopened editor's draft reflect the latest save
  // immediately, even if the caller's metadata refetch (onUpdated) hasn't
  // landed yet or never lands (e.g. it errors). null means "no local
  // override yet — read `session.label` as-is"; '' is itself a valid
  // override (an explicit clear). Naturally reset to null whenever a
  // DIFFERENT session is targeted, because the caller keys this component on
  // session.id (see the call site) — a genuinely new row always remounts
  // fresh rather than carrying over the previous row's optimistic value.
  const [optimistic, setOptimistic] = useState<Pick<Session, 'label' | 'name'> | null>(null)
  // This override is intentionally TEMPORARY, not permanent: once the
  // reconciliation effect below observes a fresh-enough metadata read has
  // landed, it is cleared so `session.label` becomes sole source of truth
  // again — otherwise a LATER independent label change (another tab, the
  // CLI, a future write) would stay silently shadowed by this stale local
  // copy for the rest of the component's mounted life, and an unrelated
  // unchanged resubmit could even PATCH the stale value back over it.

  // overrideGeneration is the `sessionFetchGeneration` baseline captured at
  // the moment save() wrote optimistic. null means "no override
  // pending". Iteration 6 reconciled by comparing session.label's VALUE to
  // what this save wrote, clearing only on an exact match — that leaves a
  // race open where a DIFFERENT client's concurrent write never matches, so
  // the override shadows it forever. A value comparison can't tell "the
  // server caught up to MY write" apart from "the server has a DIFFERENT
  // value now" — both are equally valid reasons to stop trusting the
  // override — so this keys on a generation signal instead: see the two
  // effects below for why generation must be measured by REQUEST START, not
  // by landing.
  const [overrideGeneration, setOverrideGeneration] = useState<number | null>(null)

  // sessionFetchGenerationRef mirrors the LATEST `sessionFetchGeneration`
  // prop for save() to read at PATCH-resolution time. A plain closure over
  // the destructured prop would instead capture whatever value was current
  // when save() STARTED — stale if a fetch starts WHILE this save's PATCH is
  // in flight. Assigning directly in the render body (not via a useEffect)
  // keeps it current with zero one-render lag, without itself re-rendering.
  const sessionFetchGenerationRef = useRef(sessionFetchGeneration)
  sessionFetchGenerationRef.current = sessionFetchGeneration

  // Reconcile once a read that STARTED strictly after the baseline has
  // LANDED — both conditions matter. Comparing landing order alone (as an
  // earlier version of this fix did) is unsound: a metadata fetch already in
  // flight when save() resolves can land AFTER the baseline is captured
  // while still carrying PRE-save data, since save()'s own onUpdated() call
  // only cancels it once React actually re-runs the fetch effect — a window
  // that outlives the synchronous save() call. sessionLandedGeneration is
  // keyed by that read's OWN start-order id (assigned once, at request time,
  // in the parent), so a fetch that started before the baseline can never
  // satisfy `> overrideGeneration`, no matter how late it lands. Guarded on
  // `!== null` so this never fires before a save has happened.
  useEffect(() => {
    if (overrideGeneration !== null && sessionLandedGeneration > overrideGeneration) {
      setOptimistic(null)
      setOverrideGeneration(null)
    }
  }, [sessionLandedGeneration, overrideGeneration])

  // effectiveLabel is the freshest RAW label known locally: the just-saved
  // override when one exists, else the session prop's own field. Used for
  // BOTH the precedence-resolved display value and the edit draft's initial
  // value, so reopening the editor right after a save (before the refetch
  // lands) starts from the value the user just committed, not a stale prop —
  // otherwise resubmitting unchanged would PATCH the OLD label right back.
  const effectiveLabel = (optimistic ?? session).label
  const displayValue = sessionLabel({ ...(optimistic ?? session), id: session.id })

  const startEdit = () => {
    setDraft(effectiveLabel ?? '')
    setEditing(true)
  }

  const cancelEdit = () => {
    setEditing(false)
    setDraft('')
  }

  const save = async () => {
    if (saving) return
    setSaving(true)
    try {
      const updated = await updateSessionLabel(session.id, draft)
      setOptimistic({ label: updated.label, name: updated.name })
      // Baseline = every fetch that has STARTED as of right now (via the
      // ref — see sessionFetchGenerationRef above), including one already in
      // flight. onUpdated() below starts a NEW fetch that is guaranteed a
      // higher start-order id than this baseline, so reconciliation only
      // ever fires once THAT read (or a later one) actually lands.
      setOverrideGeneration(sessionFetchGenerationRef.current)
      setEditing(false)
      onUpdated()
    } catch (e) {
      toast({
        title: 'Failed to update label',
        description: errorMessage(e),
        variant: 'destructive',
      })
    } finally {
      setSaving(false)
    }
  }

  if (editing) {
    return (
      <Input
        autoFocus
        value={draft}
        disabled={saving}
        onChange={(e) => setDraft(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === 'Enter') {
            e.preventDefault()
            void save()
          } else if (e.key === 'Escape') {
            e.preventDefault()
            cancelEdit()
          }
        }}
        onBlur={() => {
          // A real browser fires `blur` on the focused Input the instant
          // `disabled={saving}` takes effect (jsdom does not reproduce this
          // side effect, see sessionDetailPage.test.tsx). Guard against that
          // self-cancelling an in-flight save: `save()` already re-entry-
          // guards on `saving`, so only a genuine user-initiated blur (not
          // saving) should discard the draft.
          if (!saving) cancelEdit()
        }}
        placeholder="Session label (empty clears)"
        aria-label="Edit session label"
        className={cn(NAME_LINE, 'h-8 text-xl font-semibold md:max-w-xs')}
      />
    )
  }

  return (
    <button
      type="button"
      onClick={startEdit}
      className={cn(NAME_LINE, 'group flex items-center gap-1.5 min-w-0 max-w-full text-left')}
      title={isShell(session) ? 'Click to edit label' : 'Click to edit label: the agent gets the name too'}
      aria-label={`Rename session ${displayValue}`}
    >
      <span className="truncate">{displayValue}</span>
      {/* A touch screen has no hover to reveal it. */}
      <Pencil
        className={cn(
          'h-3.5 w-3.5 shrink-0 text-muted-foreground transition group-hover:opacity-100 group-focus-visible:opacity-100',
          !isTouch && 'opacity-0',
        )}
      />
    </button>
  )
}
