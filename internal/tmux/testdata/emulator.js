// The page's terminal emulator without a page, for the tests of the stream. It reads one request
// of JSON on each line and answers each with one.
const path = require('node:path')
const readline = require('node:readline')
const { createRequire } = require('node:module')

const web = createRequire(path.join(__dirname, '../../../web/package.json'))
const { Terminal } = web('@xterm/xterm')
const { Unicode11Addon } = web('@xterm/addon-unicode11')

const terminals = new Map()

function open(cols, rows) {
  // tmux keeps a cleared screen in its history, and has the widths of Unicode 11 and later.
  const term = new Terminal({ cols, rows, scrollback: 100000, allowProposedApi: true, scrollOnEraseInDisplay: true })
  term.loadAddon(new Unicode11Addon())
  term.unicode.activeVersion = '11'
  return term
}

function style(cell) {
  const color = (isDefault, isRGB, value) => (isDefault ? '' : (isRGB ? '#' : '') + value)
  const fg = color(cell.isFgDefault(), cell.isFgRGB(), cell.getFgColor())
  const bg = color(cell.isBgDefault(), cell.isBgRGB(), cell.getBgColor())
  const flags = [
    cell.isBold() && 'b', cell.isDim() && 'd', cell.isItalic() && 'i', cell.isUnderline() && 'u',
    cell.isInverse() && 'r', cell.isStrikethrough() && 's',
  ].filter(Boolean).join('')
  return fg || bg || flags ? `{${fg},${bg},${flags}}` : ''
}

// One line as text, with the style written where it changes. Blanks without one at the end are
// left out.
function render(line) {
  let out = ''
  let current = ''
  let kept = 0
  for (let x = 0; x < line.length; x++) {
    const cell = line.getCell(x)
    if (cell.getWidth() === 0) continue
    const chars = cell.getChars() || ' '
    const next = style(cell)
    if (next !== current) {
      out += next || '{}'
      current = next
    }
    out += chars
    if (chars !== ' ' || next) kept = out.length
  }
  return out.slice(0, kept)
}

function dump(term) {
  const lines = (buffer) => Array.from({ length: buffer.length }, (_, i) => render(buffer.getLine(i)))
  // The lines as written, with the rows that wrapped joined.
  const logical = []
  const normal = term.buffer.normal
  for (let i = 0; i < normal.length; i++) {
    const line = normal.getLine(i)
    let text = line.translateToString(false)
    // A wide character that has no room in the last column leaves it empty, which tmux
    // does not count as a blank of the text.
    const next = normal.getLine(i + 1)
    const last = line.getCell(term.cols - 1)
    if (next?.isWrapped && next.getCell(0).getWidth() === 2 && last.getWidth() === 1 && !last.getChars()) {
      text = text.slice(0, -1)
    }
    if (line.isWrapped && logical.length) logical[logical.length - 1] += text
    else logical.push(text)
  }
  const alternate = term.buffer.active.type === 'alternate'
  const active = term.buffer.active
  return {
    cols: term.cols,
    rows: term.rows,
    normal: lines(normal),
    logical: logical.map((l) => l.trimEnd()),
    alternate: alternate ? lines(active).slice(-term.rows) : null,
    cursor: [active.cursorX, active.cursorY],
    modes: term.modes,
    hidden: term._core.coreService.isCursorHidden,
  }
}

const write = (term, data) => new Promise((done) => term.write(data, done))

async function handle(request) {
  const { op, id } = request
  if (op === 'open') terminals.set(id, open(request.cols, request.rows))
  const term = terminals.get(id)
  if (op === 'write') {
    if (request.cols) term.resize(request.cols, request.rows)
    await write(term, Buffer.from(request.data, 'base64'))
  }
  if (op === 'close') terminals.delete(id)
  return op === 'dump' ? dump(term) : {}
}

let queue = Promise.resolve()
readline.createInterface({ input: process.stdin }).on('line', (line) => {
  queue = queue.then(async () => {
    let answer
    try {
      answer = await handle(JSON.parse(line))
    } catch (error) {
      answer = { error: String(error) }
    }
    process.stdout.write(JSON.stringify(answer) + '\n')
  })
})
