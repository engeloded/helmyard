import { act, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { Toaster } from '../components/Toaster'
import { ToastProvider } from '../components/ui/toast'
import { useToast } from '../hooks/useToast'

function Harness() {
  const { toasts, toast, dismiss } = useToast()
  return (
    <ToastProvider>
      <button onClick={() => toast({ title: 'Saved' })}>succeed</button>
      <button onClick={() => toast({ title: 'Broken', variant: 'destructive' })}>fail</button>
      <Toaster toasts={toasts} onDismiss={dismiss} />
    </ToastProvider>
  )
}

describe('Toaster', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it('takes a message away by itself, but keeps an error until it is dismissed', () => {
    render(<Harness />)
    fireEvent.click(screen.getByText('succeed'))
    fireEvent.click(screen.getByText('fail'))
    act(() => {
      vi.advanceTimersByTime(6000)
    })
    expect(screen.queryByText('Saved')).not.toBeInTheDocument()
    expect(screen.getByText('Broken')).toBeInTheDocument()
    const close = screen.getByRole('button', { name: 'Dismiss' })
    expect(close).not.toHaveClass('opacity-0')
    fireEvent.click(close)
    act(() => {
      vi.advanceTimersByTime(1000)
    })
    expect(screen.queryByText('Broken')).not.toBeInTheDocument()
  })
})
