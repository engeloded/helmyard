import { describe, it, expect, afterEach, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { Dialog, DialogContent, DialogTitle, DialogDescription } from '../components/ui/dialog'

// DialogContent mobile variant (G6): on < md it renders as a bottom-sheet
// (anchored to the bottom, slides up, rounded top — mirroring Sheet
// side="bottom"); on md+ it is the original centered modal. Both share Radix's
// focus-trap / Esc / return-focus (the primitive is unchanged — only the CSS
// classes differ), so a11y is preserved. These tests pin the class structure
// that produces the two layouts (jsdom has no layout engine, so we assert the
// responsive class tokens rather than computed positions).

function DialogOpen() {
  return (
    <Dialog defaultOpen>
      <DialogContent aria-label="Test dialog">
        <DialogTitle>Test title</DialogTitle>
        <DialogDescription>Test body</DialogDescription>
      </DialogContent>
    </Dialog>
  )
}

function contentClass(): string {
  // Radix renders the content into a Portal (document.body). The dialog content
  // is the element carrying the data-state + the role.
  return screen.getByRole('dialog').getAttribute('class') ?? ''
}

describe('DialogContent mobile variant (G6)', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('renders bottom-sheet positioning classes (mobile base)', () => {
    render(<DialogOpen />)
    const cls = contentClass()
    // Mobile bottom-sheet anchor.
    expect(cls).toContain('bottom-0')
    expect(cls).toContain('top-auto')
    expect(cls).toContain('inset-x-0')
    // Rounded top corners (bottom-sheet treatment).
    expect(cls).toContain('rounded-t-[1.75rem]')
    // Scrollable + bounded height.
    expect(cls).toContain('max-h-[92vh]')
    expect(cls).toContain('overflow-y-auto')
    // Slide-from-bottom animation.
    expect(cls).toContain('slide-in-from-bottom')
  })

  it('keeps the centered modal as md+ overrides', () => {
    render(<DialogOpen />)
    const cls = contentClass()
    // The md: overrides restore the centered modal at the desktop breakpoint.
    expect(cls).toContain('md:left-[50%]')
    expect(cls).toContain('md:top-[50%]')
    expect(cls).toContain('md:translate-x-[-50%]')
    expect(cls).toContain('md:translate-y-[-50%]')
    expect(cls).toContain('md:max-w-lg')
    expect(cls).toContain('md:rounded-[1.75rem]')
    // md: animation overrides.
    expect(cls).toContain('md:data-[state=open]:slide-in-from-top-[48%]')
  })

  it('preserves the close button + a11y semantics', () => {
    render(<DialogOpen />)
    // Radix focus-trap/Esc/return-focus come from the primitive (unchanged);
    // the close affordance is still present.
    expect(screen.getByRole('button', { name: 'Close' })).toBeInTheDocument()
    expect(screen.getByText('Test title')).toBeInTheDocument()
  })

  it('drops the old sm:rounded-lg in favor of the mobile/md split', () => {
    // Regression guard: the pre-G6 class used `sm:rounded-lg`. The mobile
    // bottom-sheet now owns `rounded-t-lg` (base) + `md:rounded-lg` (desktop),
    // so the stale `sm:` token must NOT survive.
    render(<DialogOpen />)
    expect(contentClass()).not.toContain('sm:rounded-lg')
  })
})

describe('DialogContent consumer width overrides (G6: sheet stays full-width on mobile)', () => {
  // The mobile-first base owns `max-w-none` (full-width bottom-sheet) and
  // `md:max-w-lg` (centered modal at desktop). A consumer that wants a wider
  // dialog at desktop MUST put its width override on the `md:` breakpoint. A
  // base or `sm:` override would (a) cap the mobile sheet itself and (b) with
  // `inset-x-0` + no centering, left-pin the sheet on small tablets.
  // tailwind-merge dedupes only within the SAME variant, so an `md:` consumer
  // override leaves the base `max-w-none` intact. These tests pin that contract
  // against the two real consumers (TaskDetailDialog, MatrixDispatchDialog).

  afterEach(() => vi.unstubAllGlobals())

  it('keeps the mobile sheet full-width when a consumer overrides width only at md: (wide detail dialog)', () => {
    render(
      <Dialog defaultOpen>
        <DialogContent
          aria-label="Wide detail"
          className="md:max-w-2xl max-h-[85vh] overflow-y-auto"
        >
          <DialogTitle>t</DialogTitle>
          <DialogDescription>d</DialogDescription>
        </DialogContent>
      </Dialog>
    )
    const cls = contentClass()
    // Mobile base survives — the consumer width override is on a different
    // variant, so tailwind-merge keeps both.
    expect(cls).toContain('max-w-none')
    // The consumer's width lands on md:, never as a base-level token that would
    // cap/left-pin the mobile sheet.
    expect(cls).not.toMatch(/(^|\s)max-w-2xl(\s|$)/)
    expect(cls).toContain('md:max-w-2xl')
  })

  it('keeps the mobile sheet full-width when a consumer narrows the desktop modal to md:max-w-lg', () => {
    render(
      <Dialog defaultOpen>
        <DialogContent aria-label="Dispatch" className="md:max-w-lg">
          <DialogTitle>t</DialogTitle>
          <DialogDescription>d</DialogDescription>
        </DialogContent>
      </Dialog>
    )
    const cls = contentClass()
    expect(cls).toContain('max-w-none')
    // No base-level max-w-lg token survives (it used to be `sm:max-w-lg`, which
    // left-pinned the sheet on 640-767px tablets).
    expect(cls).not.toMatch(/(^|\s)max-w-lg(\s|$)/)
    expect(cls).toContain('md:max-w-lg')
  })
})

describe('DialogContent consumer height caps (G6: desktop stays bounded)', () => {
  // The primitive's base `max-h-[92vh]` + `overflow-y-auto` ride to desktop
  // (there is NO `md:max-h-none`). A consumer `max-h` cap at base dedupes the
  // 92vh (arbitrary-vs-arbitrary merges) and applies at every breakpoint, so a
  // tall dialog stays bounded + scrollable on desktop too. This pins the
  // regression: a previous `md:max-h-none` in the primitive silently clobbered
  // TaskDetailDialog's 85vh cap at desktop (tailwind-merge v2 cannot dedupe the
  // `none` keyword against an arbitrary max-h, and the built-CSS source order
  // favored `md:max-h-none`), letting a long task detail overflow the viewport.

  afterEach(() => vi.unstubAllGlobals())

  it('has no md:max-h-none in the primitive (consumer caps must not be clobbered)', () => {
    render(<DialogOpen />)
    expect(contentClass()).not.toContain('md:max-h-none')
  })

  it('honors a consumer base max-h cap and stays bounded at desktop', () => {
    render(
      <Dialog defaultOpen>
        <DialogContent
          aria-label="Tall detail"
          className="md:max-w-2xl max-h-[85vh] overflow-y-auto"
        >
          <DialogTitle>t</DialogTitle>
          <DialogDescription>d</DialogDescription>
        </DialogContent>
      </Dialog>
    )
    const cls = contentClass()
    // The consumer's 85vh cap dedupes the primitive's 92vh base (arbitrary vs
    // arbitrary merge); the 92vh token must NOT survive alongside it.
    expect(cls).not.toContain('max-h-[92vh]')
    expect(cls).toContain('max-h-[85vh]')
    // No md: height override is emitted, so the base cap rides to desktop.
    expect(cls).not.toContain('md:max-h-none')
    expect(cls).not.toMatch(/md:max-h-\[/)
  })
})
