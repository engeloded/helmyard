import { cleanup, render } from '@testing-library/react'
import { useRef } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useKeyboardCloses } from '@/components/chat/useKeyboardCloses'

function Page() {
  const list = useRef<HTMLDivElement>(null)
  useKeyboardCloses(list)
  return (
    <>
      <div ref={list} data-testid="list"><pre data-testid="code" /></div>
      <div data-chat-box><textarea defaultValue="a draft" /></div>
      <input data-testid="other" />
    </>
  )
}

const viewport = { height: 450, offsetTop: 0, scale: 1 }

beforeEach(() => {
  vi.stubGlobal('visualViewport', Object.assign(new EventTarget(), viewport))
  vi.spyOn(document.documentElement, 'clientHeight', 'get').mockReturnValue(800)
})
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

function start() {
  const { getByTestId } = render(<Page />)
  const [list, code] = [getByTestId('list'), getByTestId('code')]
  const box = document.querySelector('textarea')!
  box.focus()
  box.setSelectionRange(3, 3)
  list.scrollTop = 1000
  let now = 0
  const send = (type: string, ys: number[] = []) => {
    const event = new Event(type, { bubbles: type !== 'scroll' })
    Object.defineProperties(event, { timeStamp: { value: now }, touches: { value: ys.map((clientY) => ({ clientX: 50, clientY })) } })
    ;(type === 'scroll' ? list : code).dispatchEvent(event)
  }
  /** One step of the finger, and of the list with it. */
  const move = (y: number, top = list.scrollTop) => {
    now += 16
    send('touchmove', [y])
    if (top === list.scrollTop) return
    list.scrollTop = top
    send('scroll')
  }
  return { list, box, send, move, wait: (ms: number) => { now += ms }, other: getByTestId('other') }
}

describe('the keyboard for the message box', () => {
  it('closes when a finger scrolls to older messages, and the draft stays', () => {
    const { box, send, move } = start()
    send('touchstart', [100])
    move(108, 994)
    expect(document.activeElement).toBe(box)
    move(130, 975)
    expect(document.activeElement).not.toBe(box)
    expect([box.value, box.selectionStart]).toEqual(['a draft', 3])
  })

  it('closes for a flick that the browser tells of late', () => {
    const { box, list, send, move, wait } = start()
    send('touchstart', [100])
    move(160)
    send('touchend')
    wait(50)
    list.scrollTop = 900
    send('scroll')
    expect(document.activeElement).not.toBe(box)
  })

  it('closes when the finger turns back to older messages', () => {
    const { box, send, move } = start()
    send('touchstart', [300])
    move(200, 1100)
    move(150, 1150)
    expect(document.activeElement).toBe(box)
    move(180, 1120)
    expect(document.activeElement).not.toBe(box)
  })

  it('stays open for all else', () => {
    const { box, list, send, move, wait } = start()
    const stays = (what: string) => expect(document.activeElement, what).toBe(box)
    send('touchstart', [300])
    move(200, 1100)
    send('touchend')
    stays('to newer messages')

    send('touchstart', [100])
    move(200)
    send('touchend')
    stays('inside a card')
    wait(1000)
    list.scrollTop = 500
    send('scroll')
    stays('the page itself, later')

    send('touchstart', [100])
    list.scrollTop = 400
    send('scroll')
    stays('the page itself, under a resting finger')

    send('touchstart', [100, 200])
    move(200, 300)
    stays('two fingers')
  })

  it('stays open while some of the conversation is selected', () => {
    const { box, list, send, move } = start()
    list.append('some words')
    document.getSelection()!.selectAllChildren(list)
    // A browser may take the focus along with a selection. A finger on a phone does not.
    box.focus()
    document.getSelection()!.selectAllChildren(list)
    send('touchstart', [100])
    move(200, 900)
    expect(document.activeElement).toBe(box)
    expect(document.getSelection()!.toString()).toBe('some words')
    document.getSelection()!.removeAllRanges()
    move(230, 870)
    expect(document.activeElement).not.toBe(box)
  })

  it('leaves any other field alone', () => {
    const { other, send, move } = start()
    other.focus()
    send('touchstart', [100])
    move(200, 900)
    expect(document.activeElement).toBe(other)
  })
})
