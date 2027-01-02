import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor, fireEvent } from '@testing-library/react'
import { APIError, type Session } from '../api/types'
import { killSession } from '../api/client'
import { make, renderDetail, resetWorld, world } from './detailHarness'

const renameMock = vi.fn()

vi.mock('../components/advanced/WebTerminal', () => ({
  WebTerminal: (props: { connectUrl: string; subprotocols?: string[] }) => {
    world.wire = props
    return <div data-testid="stub-web-terminal">terminal</div>
  },
}))
vi.mock('../api/client', () => ({
  listMessages: async () => [],
  getChat: () => Promise.reject(new APIError('Not started yet.', 409, { reason: 'no_conversation' })),
  getSession: (id: string) => {
    world.reads += 1
    return world.read ? world.read(id) : Promise.resolve(world.session)
  },
  terminalSubprotocol: 'terminal',
  terminalUrl: (id: string) => `ws://localhost:7171/api/sessions/${id}/terminal`,
  checkTerminal: () => Promise.resolve(),
  resumeSession: vi.fn(async () => ({ session: { id: 's1' }, attach_command: 'tmux attach' })),
  killSession: vi.fn(async () => ({ session: { name: 's1', state: 'dead' }, outcome: 'completed' })),
  deleteSession: vi.fn(async () => ({ deleted: true, id: 's1' })),
  updateSessionLabel: (...args: unknown[]) => renameMock(...args),
}))
vi.mock('../routes/shellContext', () => ({
  useShell: () => ({ snapshot: world.snapshot, toast: world.toast, aroundTerminal: 'page' }),
}))

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  resetWorld()
  renameMock.mockReset()
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} })
})
afterEach(() => {
  vi.clearAllMocks()
  vi.unstubAllGlobals()
})

describe('renaming a session', () => {
  it('renders the label||name||id precedence value and click-to-edit swaps in an Input', async () => {
    world.session = make({ name: 'raw-launch-name', label: '' })
    renderDetail()
    await waitFor(() => {
      expect(screen.getByTitle(/^Click to edit label/)).toBeInTheDocument()
    })
    // No label set → precedence falls back to name.
    expect(screen.getByTitle(/^Click to edit label/)).toHaveTextContent('raw-launch-name')

    fireEvent.click(screen.getByTitle(/^Click to edit label/))
    const input = screen.getByLabelText('Edit session label') as HTMLInputElement
    expect(input).toBeInTheDocument()
    expect(input.value).toBe('')
  })

  it('prefers the label over name when both are set', async () => {
    world.session = make({ name: 'raw-launch-name', label: 'my nice label' })
    renderDetail()
    await waitFor(() => {
      expect(screen.getByTitle(/^Click to edit label/)).toHaveTextContent('my nice label')
    })
  })

  it('Enter saves: calls updateSessionLabel(id, text), shows the value optimistically, and bumps the metadata refetch', async () => {
    world.session = make({ name: 'raw-launch-name', label: '' })
    renameMock.mockResolvedValue({ ...world.session, label: 'shiny new label' })
    renderDetail()
    await waitFor(() => {
      expect(screen.getByTitle(/^Click to edit label/)).toBeInTheDocument()
    })
    expect(world.reads).toBe(1)

    fireEvent.click(screen.getByTitle(/^Click to edit label/))
    const input = screen.getByLabelText('Edit session label')
    fireEvent.change(input, { target: { value: 'shiny new label' } })
    // A real server's post-save GET reflects the write it just accepted;
    // update the mock the same way so the post-save refetch below (which
    // now reconciles on ANY landed read, not just one matching the saved
    // value) resolves with realistic data instead of a stale mock.
    world.session = { ...world.session, label: 'shiny new label' }
    fireEvent.keyDown(input, { key: 'Enter' })

    await waitFor(() => {
      expect(renameMock).toHaveBeenCalledWith('s1', 'shiny new label')
    })
    // Optimistic value renders immediately, and the display swaps back from
    // the Input to the button (edit mode closes).
    await waitFor(() => {
      expect(screen.getByTitle(/^Click to edit label/)).toHaveTextContent('shiny new label')
    })
    expect(screen.queryByLabelText('Edit session label')).not.toBeInTheDocument()
    // The save reconciles via the same refreshKey idiom Resume/Kill use.
    await waitFor(() => {
      expect(world.reads).toBe(2)
    })
  })

  it('reopening the editor right after a save shows the just-saved value, not the stale session prop, before the refetch lands', async () => {
    // Regression guard for a second front-loaded codex finding: `session`
    // (the prop) still holds the PRE-save label until the refetch the save
    // triggers (onUpdated -> refreshKey bump) actually resolves. If the
    // editor were re-opened in that window and initialized its draft from
    // `session.label` directly, it would show the OLD value — so pressing
    // Enter unchanged would PATCH the old label right back, silently
    // undoing the save the user just made. The draft must instead start
    // from the latest known value (the optimistic override), not the
    // stale prop.
    world.session = make({ name: 'raw-launch-name', label: 'old label' })
    renameMock.mockResolvedValue({ ...world.session, label: 'new label' })
    // Keep the POST-save metadata refetch pending forever in this test —
    // only the initial mount fetch resolves — so `session.label` never
    // advances past 'old label' for the rest of the test.
    world.read = () => {
      if (world.reads === 1) return Promise.resolve(world.session)
      return new Promise<Session>(() => {})
    }
    renderDetail()
    await waitFor(() => {
      expect(screen.getByTitle(/^Click to edit label/)).toHaveTextContent('old label')
    })

    fireEvent.click(screen.getByTitle(/^Click to edit label/))
    let input = screen.getByLabelText('Edit session label') as HTMLInputElement
    fireEvent.change(input, { target: { value: 'new label' } })
    fireEvent.keyDown(input, { key: 'Enter' })
    await waitFor(() => {
      expect(screen.getByTitle(/^Click to edit label/)).toHaveTextContent('new label')
    })

    // Reopen immediately: the refetch triggered by the save above is still
    // pending (it never resolves in this test), so `session.label` is
    // still 'old label'. The draft must reflect the just-saved value.
    fireEvent.click(screen.getByTitle(/^Click to edit label/))
    input = screen.getByLabelText('Edit session label') as HTMLInputElement
    expect(input.value).toBe('new label')
  })

  it('reconciles the optimistic override once the post-save refetch lands, so a LATER independent label change (e.g. from the CLI or another client) is not permanently shadowed', async () => {
    // Adversarial regression guard: optimisticRawLabel used to be set once
    // after save() and never cleared, so it permanently overrode
    // session.label for the rest of the component's mounted life — even
    // once a fresh refetch confirmed a totally different, externally-made
    // change. The fix reconciles the override once session.label catches
    // up to the just-saved value; this test proves a THIRD, independent
    // refetch (simulating a Kill dialog refresh, standing in for "any
    // later metadata refetch") is then honestly reflected instead of
    // staying stuck on the stale optimistic value.
    world.session = make({ name: 'raw-launch-name', label: 'old label', state: 'running' })
    renameMock.mockResolvedValue({ ...world.session, label: 'new label' })
    renderDetail()
    await waitFor(() => {
      expect(screen.getByTitle(/^Click to edit label/)).toHaveTextContent('old label')
    })

    fireEvent.click(screen.getByTitle(/^Click to edit label/))
    const input = screen.getByLabelText('Edit session label') as HTMLInputElement
    fireEvent.change(input, { target: { value: 'new label' } })
    // The server-side value the save is about to persist — set before the
    // post-save refetch fires so that refetch (world.reads: 2)
    // returns the SAME value save() optimistically applied, letting the
    // reconciliation effect observe the match and clear the override.
    world.session = { ...world.session, label: 'new label' }
    fireEvent.keyDown(input, { key: 'Enter' })

    await waitFor(() => {
      expect(screen.getByTitle(/^Click to edit label/)).toHaveTextContent('new label')
    })
    await waitFor(() => {
      expect(world.reads).toBe(2)
    })

    // Now a LATER, independent refetch (unrelated to this editor — e.g. a
    // Kill dialog refresh) lands with a DIFFERENT label, as if another
    // client changed it in between. If the optimistic override were still
    // shadowing session.label (the bug), this would stay stuck on 'new
    // label' forever; with reconciliation, it must show the fresh value.
    world.session = { ...world.session, label: 'externally changed label' }
    // Still pending, so that the page stays and reads the session again.
    vi.mocked(killSession).mockResolvedValueOnce({ session: make({ state: 'stopping' }), outcome: 'accepted-pending', attach_command: '' })
    fireEvent.click(screen.getByTitle('End session'))
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'End session' })).toBeInTheDocument()
    })
    fireEvent.click(screen.getByRole('button', { name: 'End session' }))
    await waitFor(() => {
      expect(world.reads).toBe(3)
    })
    await waitFor(() => {
      expect(screen.getByTitle(/^Click to edit label/)).toHaveTextContent('externally changed label')
    })
  })

  it('clears the optimistic override on ANY fresh refetch landing, even when the value differs from what THIS client saved — closing the narrower race the iteration-6 value-equality fix left open', async () => {
    // Adversarial regression guard (iteration 6 -> iteration 7): the prior
    // fix cleared optimisticRawLabel only when session.label EXACTLY
    // matched the value THIS save wrote. That closes the common case (the
    // save's own refetch echoing back what it wrote) but leaves a
    // narrower race open: if a DIFFERENT client changes the label in the
    // window between this save's PATCH response and its own
    // onUpdated()-triggered refetch actually resolving, that refetch
    // lands with the OTHER client's value — which never equals what this
    // save wrote — so the old value-equality check never fires and the
    // override shadows the concurrent write forever. The fix reconciles
    // on a generation signal instead: the override clears the moment ANY
    // fresher metadata read lands, regardless of its value.
    world.session = make({ name: 'raw-launch-name', label: 'old label' })
    renameMock.mockResolvedValue({ ...world.session, label: 'new label' })
    world.read = () => {
      if (world.reads === 1) {
        return Promise.resolve(make({ name: 'raw-launch-name', label: 'old label' }))
      }
      // The 2nd fetch is the one THIS save's onUpdated() triggers. Unlike
      // the "reconciles..." test above, simulate a DIFFERENT client having
      // already changed the label by the time it resolves — it does NOT
      // echo back 'new label'.
      return Promise.resolve(make({ name: 'raw-launch-name', label: 'concurrent label from another client' }))
    }
    renderDetail()
    await waitFor(() => {
      expect(screen.getByTitle(/^Click to edit label/)).toHaveTextContent('old label')
    })

    fireEvent.click(screen.getByTitle(/^Click to edit label/))
    const input = screen.getByLabelText('Edit session label') as HTMLInputElement
    fireEvent.change(input, { target: { value: 'new label' } })
    fireEvent.keyDown(input, { key: 'Enter' })

    await waitFor(() => {
      expect(screen.getByTitle(/^Click to edit label/)).toHaveTextContent('new label')
    })
    // The post-save refetch (triggered by onUpdated) lands here — with the
    // OTHER client's value, not this save's.
    await waitFor(() => {
      expect(world.reads).toBe(2)
    })
    // Under the old value-equality reconciliation this stays stuck on
    // 'new label' forever (the concurrent value never matches, so the
    // override is never cleared). Under the generation-based fix, ANY
    // landed fetch newer than the save's baseline clears the override, so
    // the concurrent write is honestly reflected immediately.
    await waitFor(() => {
      expect(screen.getByTitle(/^Click to edit label/)).toHaveTextContent('concurrent label from another client')
    })
  })

  it('an empty submit clears the label (sends "")', async () => {
    world.session = make({ name: 'raw-launch-name', label: 'old label' })
    renameMock.mockResolvedValue({ ...world.session, label: '' })
    renderDetail()
    await waitFor(() => {
      expect(screen.getByTitle(/^Click to edit label/)).toHaveTextContent('old label')
    })

    fireEvent.click(screen.getByTitle(/^Click to edit label/))
    const input = screen.getByLabelText('Edit session label') as HTMLInputElement
    expect(input.value).toBe('old label')
    fireEvent.change(input, { target: { value: '' } })
    // As above: reflect what a real server's post-save GET would return
    // (the label cleared) so the post-save refetch — which now reconciles
    // on ANY landed read — resolves with realistic data.
    world.session = { ...world.session, label: '' }
    fireEvent.keyDown(input, { key: 'Enter' })

    await waitFor(() => {
      expect(renameMock).toHaveBeenCalledWith('s1', '')
    })
    // Cleared → precedence falls back to name.
    await waitFor(() => {
      expect(screen.getByTitle(/^Click to edit label/)).toHaveTextContent('raw-launch-name')
    })
  })

  it('Escape cancels without calling updateSessionLabel and discards the draft', async () => {
    world.session = make({ name: 'raw-launch-name', label: 'kept label' })
    renderDetail()
    await waitFor(() => {
      expect(screen.getByTitle(/^Click to edit label/)).toHaveTextContent('kept label')
    })

    fireEvent.click(screen.getByTitle(/^Click to edit label/))
    const input = screen.getByLabelText('Edit session label')
    fireEvent.change(input, { target: { value: 'discarded draft' } })
    fireEvent.keyDown(input, { key: 'Escape' })

    expect(renameMock).not.toHaveBeenCalled()
    expect(screen.queryByLabelText('Edit session label')).not.toBeInTheDocument()
    expect(screen.getByTitle(/^Click to edit label/)).toHaveTextContent('kept label')
  })

  it('shows a destructive toast and stays in edit mode when the PATCH fails', async () => {
    world.session = make({ name: 'raw-launch-name', label: 'kept label' })
    // Deferred rejection so the test can drive a blur while the save is
    // still in flight (Input is disabled={saving}) — a real browser fires
    // `blur` on a focused element the instant it becomes disabled, which
    // jsdom does NOT reproduce. Firing it explicitly here, mid-flight,
    // pins the fix against that self-cancel rather than passing merely
    // because jsdom never exercises the browser's blur-on-disable path.
    let rejectSave: (e: Error) => void = () => {}
    renameMock.mockImplementation(
      () =>
        new Promise<Session>((_resolve, reject) => {
          rejectSave = reject
        }),
    )
    renderDetail()
    await waitFor(() => {
      expect(screen.getByTitle(/^Click to edit label/)).toBeInTheDocument()
    })

    fireEvent.click(screen.getByTitle(/^Click to edit label/))
    const input = screen.getByLabelText('Edit session label') as HTMLInputElement
    fireEvent.change(input, { target: { value: 'x'.repeat(90) } })
    fireEvent.keyDown(input, { key: 'Enter' })

    // Save is now in flight: the Input is disabled.
    await waitFor(() => {
      expect(input).toBeDisabled()
    })
    // Simulate the browser's blur-on-disable side effect directly.
    fireEvent.blur(input)
    // Must NOT have self-cancelled: still editing, draft intact.
    expect(screen.getByLabelText('Edit session label')).toBeInTheDocument()
    expect((screen.getByLabelText('Edit session label') as HTMLInputElement).value).toBe(
      'x'.repeat(90),
    )

    rejectSave(new Error('label must be 80 characters or fewer'))
    await waitFor(() => {
      expect(world.toast).toHaveBeenCalledWith(
        expect.objectContaining({ title: 'Failed to update label', variant: 'destructive' }),
      )
    })
    // The draft stays editable so the user can fix and retry.
    expect(screen.getByLabelText('Edit session label')).toBeInTheDocument()
    expect((screen.getByLabelText('Edit session label') as HTMLInputElement).value).toBe(
      'x'.repeat(90),
    )
  })

  it('a genuine user blur (not saving) still cancels the edit', async () => {
    world.session = make({ name: 'raw-launch-name', label: 'kept label' })
    renderDetail()
    await waitFor(() => {
      expect(screen.getByTitle(/^Click to edit label/)).toBeInTheDocument()
    })

    fireEvent.click(screen.getByTitle(/^Click to edit label/))
    const input = screen.getByLabelText('Edit session label')
    fireEvent.change(input, { target: { value: 'discarded draft' } })
    fireEvent.blur(input)

    expect(renameMock).not.toHaveBeenCalled()
    expect(screen.queryByLabelText('Edit session label')).not.toBeInTheDocument()
    expect(screen.getByTitle(/^Click to edit label/)).toHaveTextContent('kept label')
  })

  it.each([
    ['claude', 'Click to edit label: the agent gets the name too'],
    ['shell', 'Click to edit label'],
  ] as const)('says whether an agent gets the name too (%s)', async (harness, title) => {
    world.session = make({ name: 'n', label: 'kept label', harness })
    renderDetail()
    await waitFor(() => {
      expect(screen.getByText('kept label').closest('button')).toHaveAttribute('title', title)
    })
  })

  it('gates the header/editor during a same-route navigation, never leaking session A editable under session B\'s URL', async () => {
    const sessionA = make({ id: 's1', name: 'session-a', label: 'label-a' })
    const sessionB = make({ id: 's2', name: 'session-b', label: '' })
    let resolveB: (s: Session) => void = () => {}
    world.read = (id: string) => {
      if (id === 's1') return Promise.resolve(sessionA)
      // s2's fetch stays pending until the test resolves it, simulating the
      // async gap between navigating to /sessions/s2 and its row arriving.
      return new Promise<Session>((resolve) => {
        resolveB = resolve
      })
    }
    const { router } = renderDetail()
    await waitFor(() => {
      expect(screen.getByTitle(/^Click to edit label/)).toHaveTextContent('label-a')
    })

    await router.navigate({ to: '/sessions/$sessionId', params: { sessionId: 's2' } })

    // While s2's fetch is still pending, session A's identity/editor must
    // NOT remain rendered (and editable, targeting the stale session A id)
    // under the new /sessions/s2 URL — the honest loading/no-session state
    // gates it instead. waitFor rather than a direct assertion: the
    // `currentSession`/`navigating` render-time derivation reacts to the
    // sessionId param change immediately, but the metadata effect's own
    // re-render (setLoading(true) for the new fetch) commits on a later
    // tick than the `navigate()` promise's own resolution.
    await waitFor(() => {
      expect(screen.queryByTitle(/^Click to edit label/)).not.toBeInTheDocument()
    })
    expect(screen.queryByText('label-a')).not.toBeInTheDocument()
    expect(screen.getByText('Loading session…')).toBeInTheDocument()

    resolveB(sessionB)
    await waitFor(() => {
      expect(screen.getByTitle(/^Click to edit label/)).toHaveTextContent('session-b')
    })
  })

  it('never flashes "Session not found" during a same-route navigation, before the new fetch\'s loading state can appear', async () => {
    // Regression guard for the adversarial gate finding on iteration 2: the
    // `currentSession` render-time derivation flips to null SYNCHRONOUSLY
    // the moment sessionId changes (session still holds the PREVIOUS row),
    // but `loading` only flips to true inside the metadata effect, which
    // commits on a LATER tick than the sessionId-driven re-render. Between
    // those two points, `!loading && !currentSession` was true — flashing
    // the not-found banner under the new URL before the new session's
    // fetch even starts, even though it is merely pending, not missing.
    //
    // The prior navigation test above uses `waitFor`, which (per the gate
    // finding) advances past this flash straight to the settled loading
    // state, so it never observes it. This test instead awaits the
    // navigation itself (no waitFor) and asserts on the FIRST DOM snapshot
    // available afterward — proven below to land squarely inside the
    // window the bug occupied, by temporarily reverting the `navigating`
    // gate and confirming this exact assertion fails ("Session not found"
    // appears instead of "Loading session…").
    const sessionA = make({ id: 's1', name: 'session-a', label: 'label-a' })
    world.read = (id: string) => {
      if (id === 's1') return Promise.resolve(sessionA)
      // s2's fetch never resolves in this test — only the render
      // immediately following navigation matters here.
      return new Promise<Session>(() => {})
    }
    const { router } = renderDetail()
    await waitFor(() => {
      expect(screen.getByTitle(/^Click to edit label/)).toHaveTextContent('label-a')
    })

    await router.navigate({ to: '/sessions/$sessionId', params: { sessionId: 's2' } })

    expect(screen.queryByText('Session not found. It may have been removed.')).not.toBeInTheDocument()
    expect(screen.getByText('Loading session…')).toBeInTheDocument()
  })

  it('never flashes a stale error message during a same-route navigation after the prior session\'s fetch failed', async () => {
    // Regression guard for the gate finding on iteration 3: the `navigating`
    // derivation added for the test above keyed off `session !== null`,
    // which only detects an in-flight navigation when the PRIOR fetch had
    // SUCCEEDED. When the prior fetch instead FAILS (`error` set, `session`
    // stays null), that derivation evaluates false on the first
    // post-navigation paint (its `session !== null` operand is already
    // false), so the stale `error` banner from the OLD session rendered
    // under the NEW session's URL for one paint. Fixed by deriving
    // `navigating` from `settledForId` (set in both the `.then` and
    // `.catch` branches) instead of `session`'s nullness, so the
    // error-then-navigate case is covered symmetrically with the
    // success-then-navigate case above.
    world.read = (id: string) => {
      if (id === 's1') return Promise.reject(new Error('boom: session s1 fetch failed'))
      // s2's fetch never resolves in this test — only the render
      // immediately following navigation matters here.
      return new Promise<Session>(() => {})
    }
    const { router } = renderDetail()
    await waitFor(() => {
      expect(screen.getByText('boom: session s1 fetch failed')).toBeInTheDocument()
    })

    await router.navigate({ to: '/sessions/$sessionId', params: { sessionId: 's2' } })

    expect(screen.queryByText('boom: session s1 fetch failed')).not.toBeInTheDocument()
    expect(screen.getByText('Loading session…')).toBeInTheDocument()
  })
})
