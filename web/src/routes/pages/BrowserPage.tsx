import { ExternalLink, RotateCw } from 'lucide-react'
import { useEffect, useId, useMemo, useState, type FormEvent } from 'react'
import { Button, buttonVariants } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Tip } from '@/components/ui/tip'
import { usePageTitle } from '@/hooks/usePageTitle'
import { browserAddress, isHelmyardHost, previewDocument, setBrowserAddress, webAddress } from '@/lib/workspace/browser'
import { hear, readToPane } from '@/lib/workspace/messages'
import { IN_PANE, tell } from '@/lib/workspace/pane'
import { focusedPane } from '@/lib/workspace/state'
import { getWorkspace } from '@/lib/workspace/store'

/** The address belongs to this view only. Keeping it out of the route also keeps it out of workspace storage. */
export function BrowserPage() {
  usePageTitle('Browser')
  const [page, setPage] = useState(() => {
    const url = IN_PANE ? undefined : browserAddress(focusedPane(getWorkspace()))
    return url ? { url, visit: 1 } : undefined
  })
  const [draft, setDraft] = useState(page?.url ?? '')
  const [error, setError] = useState('')
  const errorId = useId()
  const submitted = page?.url
  const preview = useMemo(() => submitted && previewDocument(submitted), [submitted])

  useEffect(() => {
    if (!IN_PANE) return
    return hear(() => window.parent, readToPane, (message) => {
      if (message.kind !== 'browser-address') return
      const url = webAddress(message.url)
      if (!url || isHelmyardHost(url)) return
      setDraft(url.href)
      setPage({ url: url.href, visit: 1 })
    })
  }, [])

  const navigate = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const url = webAddress(draft)
    if (!url) return setError('Enter a full HTTP or HTTPS URL without credentials.')
    if (isHelmyardHost(url)) return setError('Enter a URL outside Helmyard.')
    setDraft(url.href)
    setError('')
    if (IN_PANE) tell({ kind: 'browser-address', url: url.href })
    else setBrowserAddress(focusedPane(getWorkspace()), url.href)
    setPage((previous) => ({ url: url.href, visit: (previous?.visit ?? 0) + 1 }))
  }

  return (
    <section data-fill-page className="flex h-full min-h-0 flex-col bg-background">
      <h1 className="sr-only">Browser</h1>
      <form onSubmit={navigate} className="flex shrink-0 items-center gap-1.5 border-b border-border p-2">
        <Input
          aria-label="URL"
          aria-invalid={error !== ''}
          aria-describedby={error ? errorId : undefined}
          placeholder="https://example.com"
          inputMode="url"
          enterKeyHint="go"
          autoCapitalize="none"
          autoComplete="off"
          spellCheck={false}
          className="min-w-0 flex-1 text-base sm:text-sm"
          value={draft}
          onChange={(event) => {
            setError('')
            setDraft(event.target.value)
          }}
        />
        <Tip label="Reload" side="bottom">
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="shrink-0"
            aria-label="Reload"
            disabled={!preview}
            onClick={() => setPage((current) => current && { ...current, visit: current.visit + 1 })}
          >
            <RotateCw aria-hidden="true" className="h-4 w-4" />
          </Button>
        </Tip>
        {page && (
          <Tip label="Open in external browser" side="bottom">
            <a
              href={page.url}
              target="_blank"
              rel="noopener noreferrer"
              aria-label="Open in external browser"
              className={buttonVariants({ variant: 'ghost', size: 'icon', className: 'shrink-0' })}
            >
              <ExternalLink aria-hidden="true" className="h-4 w-4" />
            </a>
          </Tip>
        )}
      </form>
      {error && <p id={errorId} role="alert" className="shrink-0 px-3 py-2 text-sm text-destructive">{error}</p>}
      <p className="shrink-0 px-3 py-2 text-xs text-muted-foreground">
        {!page ? 'Enter an HTTP or HTTPS address to open a page.' : !preview
          ? 'This address can be opened in an external browser.'
          : 'If the page cannot be embedded, use Open in external browser.'}
      </p>
      {page && preview && (
        <iframe
          key={page.visit}
          srcDoc={preview}
          title="Embedded website"
          referrerPolicy="no-referrer"
          className="block min-h-0 w-full flex-1 border-0"
        />
      )}
    </section>
  )
}
