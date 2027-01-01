import { afterEach, describe, expect, it, vi } from 'vitest'
import { draggedFrom, hearDrags, type Dragged } from '@/lib/workspace/drag'

let stop = () => {}
afterEach(() => {
  stop()
  document.body.innerHTML = ''
  vi.useRealTimers()
})

function drag(html: string) {
  vi.useFakeTimers()
  document.body.innerHTML = html
  const heard: (Dragged | null)[] = []
  stop = hearDrags((what) => heard.push(what))
  const source = document.querySelector<HTMLElement>('[data-source]')!
  source.dispatchEvent(new Event('dragstart', { bubbles: true }))
  // Not before the browser has begun the drag.
  expect(heard).toEqual([])
  vi.runAllTimers()
  return { heard, source }
}

describe('what is dragged', () => {
  it.each([
    ['<a data-source href="/sessions/a?view=chat">x</a>', { kind: 'page', href: '/sessions/a?view=chat' }],
    ['<header data-drag-pane="7" data-source>x</header>', { kind: 'pane', id: 7 }],
    ['<ul><li data-drag-tab="3"><button data-source>x</button></li></ul>', { kind: 'tab', id: 3 }],
  ])('is read from %s', (html, what) => {
    expect(drag(html).heard).toEqual([what])
  })

  it.each(['<a data-source href="https://example.com/">x</a>', '<a data-source href="/history" download>x</a>', '<p data-source>x</p>'])('is nothing for %s', (html) => {
    expect(drag(html).heard).toEqual([])
  })

  it('is over at the end of the drag, also of a source that is gone', () => {
    const { heard, source } = drag('<a data-source href="/history">x</a>')
    source.remove()
    source.dispatchEvent(new Event('dragend'))
    expect(heard.at(-1)).toBeNull()
  })

  it('is over at the first word of the pointer', () => {
    const { heard } = drag('<a data-source href="/history">x</a>')
    window.dispatchEvent(new Event('pointermove'))
    expect(heard.at(-1)).toBeNull()
  })

  it('of a pane is that pane for the window', () => {
    expect(draggedFrom(4, 'pane')).toEqual({ kind: 'pane', id: 4 })
    expect(draggedFrom(4, { href: '/pulls' })).toEqual({ kind: 'page', href: '/pulls' })
    expect(draggedFrom(4, null)).toBeNull()
  })
})

describe('the picture of a drag', () => {
  function pictureOf(html: string) {
    vi.useFakeTimers()
    document.body.innerHTML = html
    stop = hearDrags(() => {})
    const setDragImage = vi.fn()
    const event = Object.assign(new Event('dragstart', { bubbles: true }), { dataTransfer: { setData: vi.fn(), setDragImage } })
    document.querySelector('[data-source]')!.dispatchEvent(event)
    return setDragImage.mock.calls[0]?.[0] as HTMLElement | undefined
  }
  const DOT = '<span data-state-dot><i></i><span class="sr-only">working</span></span>'

  it.each([
    ['a session', `<a data-source data-name="Harbour" href="/sessions/a">${DOT}<span>Harbour</span><span>5m</span></a>`, 'Harbour', '[data-state-dot]'],
    ['a page', '<a data-source href="/history"><svg></svg><span>History</span></a>', 'History', 'svg'],
    ['a page of the narrow sidebar', '<a data-source href="/history" aria-label="History"><svg></svg></a>', 'History', 'svg'],
    ['a pane', `<header data-source data-drag-pane="7"><button><svg></svg></button><div>${DOT}<h1>Bakery</h1></div></header>`, 'Bakery', '[data-state-dot]'],
    ['a tab', `<ul><li data-source data-drag-tab="3"><button>${DOT}<span>Tab 2</span><span>2</span></button></li></ul>`, 'Tab 2', '[data-state-dot]'],
  ])('is a card with the icon and the name of %s', (_, html, name, icon) => {
    const picture = pictureOf(html)!
    expect(picture.querySelector('.truncate')?.textContent).toBe(name)
    expect(picture.querySelector(icon)).not.toBeNull()
    expect(picture.textContent).not.toContain('/')
    expect(picture.isConnected).toBe(true)
    vi.runAllTimers()
    expect(picture.isConnected).toBe(false)
  })

  it('is left to the browser for what the app does not drag', () => {
    expect(pictureOf('<a data-source href="https://example.com/">x</a>')).toBeUndefined()
  })
})
