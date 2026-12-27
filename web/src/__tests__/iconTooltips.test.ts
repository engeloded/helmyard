import { describe, expect, it } from 'vitest'
import ts from 'typescript'

// Every control that shows an icon and no words has to say what it is to a pointer or a keyboard that
// rests on it. This reads the source, so that a new one without a <Tip> fails here.

const sources = import.meta.glob(['../**/*.tsx', '!../__tests__/**'], { query: '?raw', import: 'default', eager: true }) as Record<string, string>

const CONTROL = /^(button|a|Button|Link|[A-Za-z.]*Trigger|[A-Za-z]*Primitive\.(Close|Action|Cancel))$/

/** The components that draw an icon: those of lucide, and names taken from them. */
function iconNames(file: ts.SourceFile) {
  const names = new Set(['Icon', 'svg', 'StateDot'])
  for (const statement of file.statements) {
    if (!ts.isImportDeclaration(statement) || (statement.moduleSpecifier as ts.StringLiteral).text !== 'lucide-react') continue
    const bindings = statement.importClause?.namedBindings
    if (bindings && ts.isNamedImports(bindings)) bindings.elements.forEach((e) => names.add(e.name.text))
  }
  return names
}

const attributes = (node: ts.JsxElement | ts.JsxSelfClosingElement) => (ts.isJsxElement(node) ? node.openingElement : node).attributes.getText()
const tag = (node: ts.JsxElement | ts.JsxSelfClosingElement) => (ts.isJsxElement(node) ? node.openingElement : node).tagName.getText()

type Seen = 'icon' | 'words' | 'nothing'
const join = (seen: Seen[]): Seen => (seen.includes('words') ? 'words' : seen.includes('icon') ? 'icon' : 'nothing')

/** What a part of a control shows. */
function shows(node: ts.Node, icons: Set<string>): Seen {
  if (ts.isJsxText(node)) return /[\p{L}\p{N}]/u.test(node.text) ? 'words' : node.text.trim() ? 'icon' : 'nothing'
  if (ts.isJsxExpression(node)) return node.expression ? shows(node.expression, icons) : 'nothing'
  if (ts.isParenthesizedExpression(node)) return shows(node.expression, icons)
  if (ts.isConditionalExpression(node)) return join([shows(node.whenTrue, icons), shows(node.whenFalse, icons)])
  if (ts.isBinaryExpression(node)) return shows(node.right, icons)
  if (ts.isJsxFragment(node)) return join(node.children.map((c) => shows(c, icons)))
  if (ts.isJsxElement(node) || ts.isJsxSelfClosingElement(node)) {
    if (icons.has(tag(node))) return 'icon'
    // Words that are hidden at some width leave the icon alone there.
    if (/className=.*(sr-only|[" ']hidden )/.test(attributes(node))) return 'nothing'
    if (ts.isJsxElement(node)) return join(node.children.map((c) => shows(c, icons)))
    return /aria-hidden/.test(attributes(node)) ? 'icon' : 'words'
  }
  return node.kind === ts.SyntaxKind.NullKeyword ? 'nothing' : 'words'
}

export function bareIconControls(name: string, text: string) {
  const file = ts.createSourceFile(name, text, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX)
  const icons = iconNames(file)
  const bare: string[] = []
  const walk = (node: ts.Node, tipped: boolean) => {
    if (ts.isJsxElement(node) || ts.isJsxSelfClosingElement(node)) {
      const control = CONTROL.test(tag(node)) && !/asChild/.test(attributes(node))
      const iconOnly = ts.isJsxElement(node) ? join(node.children.map((c) => shows(c, icons))) === 'icon' : /size="icon"/.test(attributes(node))
      if (control && iconOnly && !tipped) bare.push(`${name}:${file.getLineAndCharacterOfPosition(node.getStart()).line + 1}`)
      tipped = tipped || tag(node) === 'Tip'
    }
    ts.forEachChild(node, (child) => walk(child, tipped))
  }
  walk(file, false)
  return bare
}

describe('icon-only controls', () => {
  it('finds one with no tooltip', () => {
    const bad = `import { X } from 'lucide-react'
      const a = <button aria-label="Close"><X /></button>
      const b = <Tip label="Close"><button aria-label="Close"><X /></button></Tip>
      const c = <button><X />Close</button>
      const d = <Button><X /><span className="max-lg:sr-only">Close</span></Button>
      const e = <button><X aria-hidden="true" /><span className="hidden md:inline">Close</span></button>`
    expect(bareIconControls('x.tsx', bad)).toEqual(['x.tsx:2', 'x.tsx:5', 'x.tsx:6'])
  })

  it('has a tooltip on each', () => {
    expect(Object.entries(sources).flatMap(([name, text]) => bareIconControls(name, text))).toEqual([])
  })
})
