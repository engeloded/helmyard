import type { ReactNode } from 'react'
import ReactMarkdown, { type Components } from 'react-markdown'
import remarkGfm from 'remark-gfm'
import rehypeSanitize, { defaultSchema } from 'rehype-sanitize'

// rehype-sanitize schema: extend the safe default to allow `className` on <code>
// only (so a fence keeps the name of its language for the code renderer)
// without permitting class injection anywhere else. Everything else stays at the
// strict default (no <script>, no on* handlers, no arbitrary HTML).
const sanitizeSchema = {
  ...defaultSchema,
  attributes: {
    ...defaultSchema.attributes,
    code: ['className'],
  },
}

interface HtmlNode {
  type: string
  value?: string
  tagName?: string
  properties?: Record<string, never>
  children?: HtmlNode[]
}

/** Shows HTML as the text it was written as. Sanitizing alone would take it out without a word,
 *  such as the <Foo> that an agent writes about. */
function rehypeHtmlAsText() {
  const asText = (node: HtmlNode, block: boolean): HtmlNode => {
    if (node.type !== 'raw') return { ...node, children: node.children?.map((child) => asText(child, node.type === 'root')) }
    const text = node.value ?? ''
    if (!block) return { type: 'text', value: text }
    const lines = text.split('\n').flatMap((line, i): HtmlNode[] => {
      const shown = { type: 'text', value: line }
      return i === 0 ? [shown] : [{ type: 'element', tagName: 'br', properties: {}, children: [] }, shown]
    })
    return { type: 'element', tagName: 'p', properties: {}, children: lines }
  }
  return (tree: HtmlNode) => asText(tree, false)
}

/** Markdown is the one way the app renders markdown it did not write itself. HTML in it stays
 *  text. `components` says how each element looks. */
export function Markdown({ body, components }: { body: string; components: Components }) {
  return (
    <ReactMarkdown remarkPlugins={[remarkGfm]} rehypePlugins={[rehypeHtmlAsText, [rehypeSanitize, sanitizeSchema]]} components={components}>
      {body}
    </ReactMarkdown>
  )
}

/** The text of a code element. */
export function codeText(children: ReactNode): string {
  if (typeof children === 'string') return children
  if (Array.isArray(children)) return children.map((c) => (typeof c === 'string' ? c : '')).join('')
  return ''
}

/** Whether a code element is a block of its own rather than a word in a line. */
export function isCodeBlock(className: string, text: string): boolean {
  return /language-/.test(className) || text.includes('\n')
}
