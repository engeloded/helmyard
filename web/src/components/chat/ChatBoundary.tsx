import { Component, createContext, useContext, type ReactNode } from 'react'
import { AlertCircle } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'

// What Chat draws comes from what the agents write, which changes with their versions. Whatever
// cannot be drawn stays in its own place, and the way to the terminal stays open.

/** Null where nothing offers a terminal. */
const OpenTerminal = createContext<(() => void) | null>(null)

interface GuardProps {
  /** What the children are drawn from. Another one is tried again. */
  of?: unknown
  /** Gets what tries the children again. */
  fallback: (retry: () => void) => ReactNode
  children: ReactNode
}

class Guard extends Component<GuardProps, { of: unknown; failed: boolean }> {
  state = { of: this.props.of, failed: false }
  static getDerivedStateFromError() {
    return { failed: true }
  }
  static getDerivedStateFromProps({ of }: GuardProps, state: { of: unknown }) {
    return of === state.of ? null : { of, failed: false }
  }
  retry = () => this.setState({ failed: false })
  render() {
    return this.state.failed ? this.props.fallback(this.retry) : this.props.children
  }
}

function TerminalButton() {
  const open = useContext(OpenTerminal)
  if (!open) return null
  return (
    <Button variant="outline" size="sm" className="min-tap-44" onClick={open}>
      Open Terminal
    </Button>
  )
}

/** CannotShow stands in the place of a part of the conversation. */
export function CannotShow({ children }: { children: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
      <p className="text-[13px] text-muted-foreground">{children}</p>
      <TerminalButton />
    </div>
  )
}

/** It calls while it is drawn, so that what fails there is inside the boundary. */
const Drawn = ({ draw }: { draw: () => ReactNode }) => draw()

/** ChatRowBoundary keeps a row that cannot be drawn from taking the others with it. */
export function ChatRowBoundary({ of, draw }: { of: unknown; draw: () => ReactNode }) {
  return (
    <Guard of={of} fallback={() => <CannotShow>Something here cannot be shown. See Terminal.</CannotShow>}>
      <Drawn draw={draw} />
    </Guard>
  )
}

interface PartProps {
  /** What it is drawn from. Another one is tried again. */
  of?: unknown
  title: string
  says?: string
  /** Gets out of this part. */
  leave?: { words: string; onClick: () => void }
  className?: string
  children: ReactNode
}

/** ChatPartBoundary keeps a part of Chat that cannot be drawn from taking the rest with it. */
export function ChatPartBoundary({ of, title, says, leave, className, children }: PartProps) {
  return (
    <Guard
      of={of}
      fallback={(retry) => (
        <div role="alert" className={cn('flex min-h-0 flex-col items-center justify-center gap-3 overflow-y-auto px-4 py-6 text-center', className)}>
          <AlertCircle aria-hidden="true" className="h-6 w-6 shrink-0 text-destructive-text" />
          <h2 className="text-base font-semibold">{title}</h2>
          {says && <p className="text-sm text-muted-foreground">{says}</p>}
          <div className="flex flex-wrap justify-center gap-2">
            <TerminalButton />
            <Button variant="ghost" size="sm" className="min-tap-44" onClick={retry}>
              Try again
            </Button>
            {leave && (
              <Button variant="ghost" size="sm" className="min-tap-44" onClick={leave.onClick}>
                {leave.words}
              </Button>
            )}
          </div>
        </div>
      )}
    >
      {children}
    </Guard>
  )
}

/** ChatBoundary stands around all of Chat. */
export function ChatBoundary({ onTerminal, children }: { onTerminal: () => void; children: ReactNode }) {
  return (
    <OpenTerminal.Provider value={onTerminal}>
      <ChatPartBoundary title="Chat cannot show this conversation" says="The session itself goes on. Terminal has everything." className="flex-1">
        {children}
      </ChatPartBoundary>
    </OpenTerminal.Provider>
  )
}
