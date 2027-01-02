import { Link } from '@tanstack/react-router'
import { ArrowLeft, Code, RotateCw } from 'lucide-react'
import { useId, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { devToolsAddress } from '@/api/browser'
import { BrowserClipboard } from '@/components/browser/BrowserClipboard'
import { BrowserScreen } from '@/components/browser/BrowserScreen'
import { BayShore } from '@/components/scene/BayShore'
import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from '@/components/ui/alert-dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Tip } from '@/components/ui/tip'
import { useBrowserStream } from '@/hooks/useBrowserStream'
import { usePageTitle } from '@/hooks/usePageTitle'
import { usePanePlace } from '@/hooks/usePane'
import { useCoarsePointer } from '@/lib/useCoarsePointer'
import { cn } from '@/lib/utils'
import { useSidebarLayout } from '@/lib/view'
import { enteredWebAddress, webAddress } from '@/lib/workspace/browser'
import { IN_PANE } from '@/lib/workspace/pane'
import { BackButton } from '../BackButton'
import { useShell } from '../shellContext'

export function BrowserPage() {
  usePageTitle('Browser')
  const { browser } = useShell()
  const touch = useCoarsePointer()
  const hasSidebar = useSidebarLayout()
  const back = hasSidebar && <BackButton iconOnly />
  const { shown } = usePanePlace()
  const runtime = browser?.runtime
  const unavailable = runtime?.reason || (runtime ? 'Chromium is unavailable.'
    : runtime === null ? 'Could not check Chromium availability.' : 'Checking Chromium…')
  return (
    <section data-fill-page className="flex h-full min-h-0 flex-col bg-background">
      <h1 className="sr-only">Browser</h1>
      {browser?.canBrowse && !touch
        ? ((!IN_PANE || shown) && <BrowserViewer back={back} />)
        : (
          <div className="relative isolate min-h-0 flex-1 space-y-2 px-4 py-5 text-sm text-muted-foreground">
            <BayShore />
            {back}
            <p role="status">{touch ? 'Browser is available on desktop.' : unavailable}</p>
            {touch && <Link to="/" className="text-foreground underline underline-offset-4">Go to Overview</Link>}
            {!touch && runtime?.supported && (
              <Link to="/settings/$section" params={{ section: 'general' }} hash="browser" className="text-foreground underline underline-offset-4">
                Manage Chromium in Settings
              </Link>
            )}
          </div>
        )}
    </section>
  )
}

function BrowserViewer({ back }: { back: ReactNode }) {
  const stream = useBrowserStream()
  const { approval, disconnected, connectionError, image, imageHost, send, state } = stream
  const control = state?.control === true
  const [draft, setDraft] = useState<string | null>(null)
  const [error, setError] = useState('')
  const [toolsView, setToolsView] = useState<string>()
  // Drop an inspector when control is lost or its stream changes.
  const toolsOpen = control && !!state.view && state.view === toolsView
  const address = useRef<HTMLInputElement>(null)
  const clipboard = useRef<HTMLButtonElement>(null)
  const errorId = useId()
  const description = useId()
  const currentUrl = state?.url && webAddress(state.url) ? state.url : ''
  const focusAddress = () => address.current?.focus()

  if (toolsView && (!control || toolsView !== state.view)) setToolsView(undefined)

  const go = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (!control) return
    const url = enteredWebAddress(draft ?? currentUrl)
    if (!url) return setError('Enter an HTTP or HTTPS address without credentials.')
    setError('')
    if (stream.navigate(url.href)) setDraft(null)
  }

  return (
    <>
      <form onSubmit={go} data-browser-bar className="flex shrink-0 items-center gap-1 border-b border-border p-2">
        {back}
        <Tip label="Page back" side="bottom">
          <Button type="button" variant="ghost" size="icon" aria-label="Page back" disabled={!control || !state.back} onClick={() => send({ kind: 'back' })}>
            <ArrowLeft aria-hidden="true" className="size-4" />
          </Button>
        </Tip>
        <Tip label="Reload" side="bottom">
          <Button type="button" variant="ghost" size="icon" aria-label="Reload" disabled={!control || !currentUrl} onClick={() => send({ kind: 'reload' })}>
            <RotateCw aria-hidden="true" className="size-4" />
          </Button>
        </Tip>
        <div className="@container relative min-w-0 flex-1">
          <Input
            ref={address}
            aria-label="URL"
            aria-invalid={error !== ''}
            aria-describedby={error ? errorId : undefined}
            placeholder="https://example.com"
            inputMode="url"
            enterKeyHint="go"
            autoCapitalize="none"
            autoComplete="off"
            spellCheck={false}
            readOnly={!control}
            className={cn('w-full', state?.loading && '@min-[12rem]:pr-20')}
            value={control ? draft ?? currentUrl : currentUrl}
            onChange={(event) => {
              setError('')
              setDraft(event.target.value)
            }}
            onKeyDown={(event) => {
              if (event.key !== 'Escape') return
              setDraft(null)
              setError('')
            }}
          />
          {/* A row above the page would resize the page twice at every load. In a narrow pane there is no room to see it. */}
          {state?.loading && <p role="status" className="sr-only text-sm text-muted-foreground @min-[12rem]:not-sr-only @min-[12rem]:pointer-events-none @min-[12rem]:absolute @min-[12rem]:inset-y-0 @min-[12rem]:right-3 @min-[12rem]:flex @min-[12rem]:items-center">Loading…</p>}
        </div>
        <Button type="submit" size="sm" className="shrink-0" disabled={!control || !(draft ?? currentUrl).trim()}>Go</Button>
        {control && <BrowserClipboard trigger={clipboard} selection={stream.selection} send={send} />}
        <Tip label="DevTools" side="bottom">
          <Button type="button" variant="ghost" size="icon" aria-label="DevTools" aria-pressed={toolsOpen} disabled={!control || !state.view} onClick={() => setToolsView(toolsOpen ? undefined : state?.view)}>
            <Code aria-hidden="true" className="size-4" />
          </Button>
        </Tip>
      </form>
      <div className="flex min-h-0 flex-1 flex-col">
        {!state && (
          <div className="flex flex-wrap items-center gap-2 px-3 py-2 text-sm text-muted-foreground">
            <p role="status">{disconnected ? connectionError || 'Chromium disconnected.' : 'Connecting to Chromium…'}</p>
            {disconnected && <Button type="button" variant="outline" size="sm" onClick={stream.reconnect}>Reconnect</Button>}
          </div>
        )}
        {state && (!control || state.secondary) && (
          <div className="flex flex-wrap items-center gap-2 border-b border-border px-3 py-1.5 text-sm text-muted-foreground">
            {!control && <><p>View only</p><Button type="button" variant="outline" size="sm" onClick={() => send({ kind: 'take' })}>Take control</Button></>}
            {control && state.secondary && <Button type="button" variant="outline" size="sm" onClick={() => send({ kind: 'return' })}>Return to main page</Button>}
          </div>
        )}
        {error && control && <p id={errorId} role="alert" className="px-3 py-2 text-sm text-destructive-text">{error}</p>}
        {state?.error && <p role="alert" className="break-words px-3 py-2 text-sm text-destructive-text">{state.error}</p>}
        <p id={description} className="sr-only">{state?.title && `${state.title}. `}Press F6 to move focus out of the webpage.</p>
        <BrowserScreen control={control} target={state?.target} image={image} imageHost={imageHost} send={send} focusAddress={focusAddress} copySelection={() => clipboard.current?.click()} description={description} />
        {toolsOpen && (
          <iframe
            key={state?.target}
            title="Chromium DevTools"
            src={devToolsAddress(toolsView)}
            className="block h-[42%] min-h-0 w-full shrink-0 border-0 border-t border-border"
          />
        )}
      </div>
      <AlertDialog open={control && !!approval} onOpenChange={(open) => { if (!open) stream.dismiss() }}>
        {approval && (
          <AlertDialogContent onCloseAutoFocus={(event) => { event.preventDefault(); focusAddress() }}>
            <AlertDialogHeader>
              <AlertDialogTitle>Allow access to this private address?</AlertDialogTitle>
              <AlertDialogDescription className="break-all">
                Chromium wants to open {approval.origin} at {approval.addresses.join(', ')} from the SessionBay machine.
              </AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>Cancel</AlertDialogCancel>
              {approval.canAdd && <AlertDialogAction onClick={() => stream.approve(true)}>Allow and reload current page</AlertDialogAction>}
              <AlertDialogAction onClick={() => stream.approve()}>Allow and open</AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        )}
      </AlertDialog>
    </>
  )
}
