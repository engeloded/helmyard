import { memo } from 'react'
import type { Components } from 'react-markdown'
import { codeText, isCodeBlock, Markdown } from '@/components/Markdown'
import { cn } from '@/lib/utils'
import { CopyButton } from './ChatCopy'
import { showHidden } from './showHidden'

function CodeBlock({ language, text }: { language: string; text: string }) {
  return (
    <div data-code className="overflow-hidden rounded-lg border border-border bg-card">
      <div className="flex items-center justify-between pl-3.5 pr-1 pt-1 text-[13px] text-muted-foreground">
        <span>{language || 'text'}</span>
        <CopyButton text={text} what="this code" />
      </div>
      <pre dir="ltr" className="overflow-x-auto px-3.5 pb-3 pt-1 text-[12.5px] leading-relaxed md:text-[13px]">
        <code>{showHidden(text)}</code>
      </pre>
    </div>
  )
}

/** The area to tap of the button below a message reaches over its last line. The link wins there. */
const LINK = 'relative z-[1] text-primary underline underline-offset-2'

const isWebLink = (href?: string) => /^(https?:|mailto:)/i.test(href ?? '')

/** What the agent wrote may name anything, so only a link to the web leads anywhere, and a
 *  picture is only read when the user opens it. */
const COMPONENTS: Components = {
  pre: ({ children }) => <>{children}</>,
  code: ({ className, children }) => {
    const text = codeText(children)
    if (isCodeBlock(className ?? '', text)) {
      return <CodeBlock language={/language-([^\s]+)/.exec(className ?? '')?.[1] ?? ''} text={text.replace(/\n$/, '')} />
    }
    return <code dir="ltr" className="break-words rounded bg-muted px-[5px] py-[1.5px] text-[0.87em]">{showHidden(text)}</code>
  },
  a: ({ href, children }) =>
    isWebLink(href) ? (
      <a href={href} target="_blank" rel="noopener noreferrer" className={cn('break-words', LINK)}>
        {children}
      </a>
    ) : (
      <span>{children}</span>
    ),
  img: ({ src, alt }) =>
    typeof src === 'string' && isWebLink(src) ? (
      <a href={src} target="_blank" rel="noopener noreferrer" className={LINK}>
        {alt || 'Picture'}
      </a>
    ) : (
      <span>{alt}</span>
    ),
  h1: ({ children }) => <h3 className="pt-1.5 text-lg font-semibold">{children}</h3>,
  h2: ({ children }) => <h3 className="pt-1.5 text-[17px] font-semibold">{children}</h3>,
  h3: ({ children }) => <h4 className="pt-1 font-semibold">{children}</h4>,
  h4: ({ children }) => <h5 className="font-semibold">{children}</h5>,
  p: ({ children }) => <p className="max-w-[72ch]">{children}</p>,
  ul: ({ children }) => <ul className="max-w-[72ch] list-disc space-y-1 pl-5 marker:text-muted-foreground">{children}</ul>,
  ol: ({ children, start }) => (
    <ol start={start} className="max-w-[72ch] list-decimal space-y-1 pl-6 marker:text-muted-foreground">
      {children}
    </ol>
  ),
  li: ({ children }) => <li className="[&>ol]:mt-1 [&>ul]:mt-1">{children}</li>,
  strong: ({ children }) => <strong className="font-semibold">{children}</strong>,
  hr: () => <hr className="border-border" />,
  blockquote: ({ children }) => <blockquote className="space-y-2.5 border-l-2 border-input pl-4 text-muted-foreground">{children}</blockquote>,
  table: ({ children }) => (
    <div className="overflow-x-auto rounded-lg border border-border bg-card">
      <table className="w-full text-sm">{children}</table>
    </div>
  ),
  th: ({ children }) => <th className="border-b border-border px-3 py-2 text-left font-semibold">{children}</th>,
  td: ({ children }) => <td className="border-t border-border px-3 py-2 align-top">{children}</td>,
}

/** ChatText is what the agent wrote. */
export const ChatText = memo(function ChatText({ text }: { text: string }) {
  return (
    <div className="space-y-2.5 break-words text-[15px] leading-relaxed">
      <Markdown body={text} components={COMPONENTS} />
    </div>
  )
})
