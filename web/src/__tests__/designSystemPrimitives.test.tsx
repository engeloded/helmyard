import { describe, it, expect } from 'vitest'
import { render, screen } from '@testing-library/react'
import {
  Dialog,
  DialogContent,
  DialogTitle,
} from '../components/ui/dialog'
import { Sheet, SheetContent, SheetTitle } from '../components/ui/sheet'
import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogTitle,
} from '../components/ui/alert-dialog'
import { ToastProvider, ToastViewport, Toast, ToastClose, ToastTitle } from '../components/ui/toast'
import {
  Select,
  SelectTrigger,
  SelectValue,
  SelectContent,
  SelectItem,
} from '../components/ui/select'

// G6 ( --overlay token,  min-tap-44 on shared Close/Select primitives): these
// tests pin the shared primitives directly (not through a feature consumer) so a
// future regression in any ONE of them (a re-added bg-black/80, a dropped
// min-tap-44) is caught at the primitive, not rediscovered per-consumer.

describe('Dialog — overlay token + close tap target', () => {
  it('DialogOverlay uses the bg-overlay token, never a raw bg-black literal', () => {
    render(
      <Dialog open>
        <DialogContent>
          <DialogTitle>Title</DialogTitle>
        </DialogContent>
      </Dialog>,
    )
    const overlay = document.querySelector('[class*="bg-overlay"]')
    expect(overlay).not.toBeNull()
    expect(document.querySelector('[class*="bg-black"]')).toBeNull()
  })

  it('DialogClose meets the min-tap-44 floor', () => {
    render(
      <Dialog open>
        <DialogContent>
          <DialogTitle>Title</DialogTitle>
        </DialogContent>
      </Dialog>,
    )
    const closeButton = screen.getByRole('button', { name: /close/i })
    expect(closeButton.className).toMatch(/\bmin-tap-44\b/)
  })
})

describe('Sheet — overlay token + close tap target', () => {
  it('SheetOverlay uses the bg-overlay token, never a raw bg-black literal', () => {
    render(
      <Sheet open>
        <SheetContent>
          <SheetTitle>Title</SheetTitle>
        </SheetContent>
      </Sheet>,
    )
    const overlay = document.querySelector('[class*="bg-overlay"]')
    expect(overlay).not.toBeNull()
    expect(document.querySelector('[class*="bg-black"]')).toBeNull()
  })

  it('SheetClose meets the min-tap-44 floor', () => {
    render(
      <Sheet open>
        <SheetContent>
          <SheetTitle>Title</SheetTitle>
        </SheetContent>
      </Sheet>,
    )
    const closeButton = screen.getByRole('button', { name: /close/i })
    expect(closeButton.className).toMatch(/\bmin-tap-44\b/)
  })
})

describe('AlertDialog — overlay token', () => {
  it('AlertDialogOverlay uses the bg-overlay token, never a raw bg-black literal', () => {
    render(
      <AlertDialog open>
        <AlertDialogContent>
          <AlertDialogTitle>Title</AlertDialogTitle>
        </AlertDialogContent>
      </AlertDialog>,
    )
    const overlay = document.querySelector('[class*="bg-overlay"]')
    expect(overlay).not.toBeNull()
    expect(document.querySelector('[class*="bg-black"]')).toBeNull()
  })
})

describe('Toast — close tap target', () => {
  it('ToastClose meets the min-tap-44 floor', () => {
    render(
      <ToastProvider>
        <Toast open>
          <ToastTitle>Hi</ToastTitle>
          <ToastClose />
        </Toast>
        <ToastViewport />
      </ToastProvider>,
    )
    const closeButton = screen.getByRole('button')
    expect(closeButton.className).toMatch(/\bmin-tap-44\b/)
  })

  it('Toast reserves right-padding clearing the enlarged Close footprint', () => {
    // The min-tap-44 ToastClose is absolute at right-2 (8px) and up to 44px wide
    // on a touch/coarse-pointer viewport → a ~52px footprint from the panel edge.
    // The container must reserve at least that much right-padding so trailing
    // content never underlaps the close control. pr-14 = 56px ≥ 52px; the stale
    // pr-8 = 32px would underlap. Mirrors the Dialog (pr-10) / Sheet (pr-16)
    // clearance already asserted structurally via those primitives.
    render(
      <ToastProvider>
        <Toast open>
          <ToastTitle>Hi</ToastTitle>
          <ToastClose />
        </Toast>
        <ToastViewport />
      </ToastProvider>,
    )
    const closeButton = screen.getByRole('button')
    const toastRoot = closeButton.closest('li') ?? closeButton.parentElement
    expect(toastRoot).not.toBeNull()
    // Container clears the ~52px close footprint (pr-14 = 56px), not the stale pr-8 (32px).
    expect(toastRoot!.className).toMatch(/\bpr-14\b/)
    expect(toastRoot!.className).not.toMatch(/\bpr-8\b/)
  })
})

describe('Select — trigger + item tap targets', () => {
  it('SelectTrigger meets the min-tap-44 floor', () => {
    render(
      <Select defaultValue="a">
        <SelectTrigger aria-label="pick">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value="a">A</SelectItem>
        </SelectContent>
      </Select>,
    )
    const trigger = screen.getByRole('combobox')
    expect(trigger.className).toMatch(/\bmin-tap-44\b/)
  })
})

// A slide would add to the centring and carry the buttons away from a click. The browser tests measure it
// for the other dialog.
describe('an opening AlertDialog', () => {
  it('stays where it is', () => {
    render(
      <AlertDialog defaultOpen>
        <AlertDialogContent>
          <AlertDialogTitle>t</AlertDialogTitle>
          <AlertDialogDescription>d</AlertDialogDescription>
        </AlertDialogContent>
      </AlertDialog>,
    )
    expect(screen.getByRole('alertdialog').className).not.toContain('slide-')
  })
})
