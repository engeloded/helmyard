import { act, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AFTER_SEND_MS, ESC_APART_MS, PhoneInput } from '@/components/advanced/own/PhoneInput'
import { usePhoneKeys, type TerminalAgent } from '@/components/advanced/own/usePhoneKeys'
import type { Delivery } from '@/components/advanced/terminalLink'

const sendBytes = vi.fn()
const send = vi.fn()
const notify = vi.fn()
const returned = vi.fn()
let terminals = 0
let draftKey = ''

beforeEach(() => {
  vi.useFakeTimers()
  draftKey = `phone${++terminals}`
  for (const mock of [sendBytes, send, notify, returned]) mock.mockReset()
  send.mockReturnValue(true)
})
afterEach(() => {
  vi.useRealTimers()
})

function Input({ agent, up = false }: { agent: TerminalAgent; up?: boolean }) {
  const keys = usePhoneKeys({ agent, send: sendBytes, notify })
  return (
    <PhoneInput keys={keys} agent={agent} draftKey={draftKey} send={send} onReturned={returned} onPhotos={() => {}} onZoom={() => {}}
      cursorKeyMode={() => false} reading={{ isUp: up, newLines: up ? 3 : 0 }} onEnd={() => {}} pageBack={<button type="button">Back</button>} />
  )
}
const idle: TerminalAgent = { harness: 'claude', working: false, idle: true }
const show = (agent: Partial<TerminalAgent> = {}, up?: boolean) => render(<Input agent={{ ...idle, ...agent }} up={up} />)

const button = (name: string | RegExp) => screen.getByRole('button', { name })
const box = () => screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Message' })
/** A finger's tap: pointer events, and a click that says it came of them. */
const tap = (name: string | RegExp) => {
  const target = button(name)
  fireEvent.pointerDown(target, { button: 0 })
  fireEvent.pointerUp(target, { button: 0, isPrimary: true })
  fireEvent.click(target, { detail: 1 })
}
const type = (value: string) => fireEvent.change(box(), { target: { value } })
const sent = () => sendBytes.mock.calls.map(([bytes]) => bytes)

describe('the phone’s input', () => {
  it('has one row of keys, each with its bytes', () => {
    show()
    for (const name of ['Escape', 'Shift Tab', 'Tab', 'Arrow up', 'Arrow down']) tap(name)
    tap('More keys')
    for (const name of ['Arrow left', 'Arrow right', 'Home', 'End', 'Page up', 'Page down']) tap(name)
    expect(sent()).toEqual(['\x1b', '\x1b[Z', '\t', '\x1b[A', '\x1b[B', '\x1b[D', '\x1b[C', '\x1b[H', '\x1b[F', '\x1b[5~', '\x1b[6~'])
    expect(button('Back')).toBeInTheDocument()
  })

  it('repeats an arrow while it is held, and stops when it is let go', () => {
    show()
    fireEvent.pointerDown(button('Arrow up'), { button: 0 })
    act(() => void vi.advanceTimersByTime(400 + 80 * 3))
    fireEvent.pointerUp(button('Arrow up'), { button: 0 })
    act(() => void vi.advanceTimersByTime(1000))
    expect(sent()).toHaveLength(4)
  })

  it('sends Esc twice as two keys', () => {
    show()
    tap('More keys')
    tap('Escape twice')
    expect(sent()).toEqual(['\x1b'])
    act(() => void vi.advanceTimersByTime(ESC_APART_MS))
    expect(sent()).toEqual(['\x1b', '\x1b'])
  })

  it('takes the next typed letter with an armed Ctrl, once, and leaves the box as it was', () => {
    show()
    type('ab')
    tap('Ctrl')
    expect(box()).toHaveAttribute('placeholder', 'Ctrl + …')
    // A keyboard that composes has not ended its word yet.
    fireEvent.compositionStart(box())
    type('abc')
    expect(sent()).toEqual(['\x03'])
    expect(box()).toHaveValue('ab')
    fireEvent.compositionEnd(box(), { data: 'c' })
    type('abd')
    expect(sent()).toEqual(['\x03'])
    expect(box()).toHaveValue('abd')
    expect(button('Ctrl')).toHaveAttribute('aria-pressed', 'false')
  })

  it('keeps a locked Ctrl for the keys after it', () => {
    show()
    tap('Ctrl')
    tap('Ctrl')
    type('a')
    type('e')
    expect(sent()).toEqual(['\x01', '\x05'])
    tap('Ctrl')
    expect(button('Ctrl')).toHaveAttribute('aria-pressed', 'false')
  })

  it('holds Ctrl for all keys pressed while a finger is on it', () => {
    show()
    fireEvent.pointerDown(button('Ctrl'), { button: 0 })
    tap('Arrow up')
    type('w')
    fireEvent.pointerUp(button('Ctrl'), { button: 0 })
    tap('Arrow up')
    expect(sent()).toEqual(['\x1b[1;5A', '\x17', '\x1b[A'])
  })

  it('arms Alt from the keys behind ⋯, which then make way for the keyboard', () => {
    show()
    tap('More keys')
    tap('Alt')
    expect(screen.queryByRole('group', { name: 'More keys' })).not.toBeInTheDocument()
    type('b')
    expect(sent()).toEqual(['\x1bb'])
  })

  it('leaves the caret where it was after a key that an armed Ctrl took', () => {
    show()
    type('hello')
    box().focus()
    tap('Ctrl')
    type('helloc')
    expect(box()).toHaveFocus()
    expect([box().selectionStart, box().selectionEnd]).toEqual([5, 5])
    tap('Ctrl')
    // The keyboard put the letter in the middle, with the caret after it.
    fireEvent.change(box(), { target: { value: 'hecllo', selectionStart: 3, selectionEnd: 3 } })
    expect([box().selectionStart, box().selectionEnd]).toEqual([2, 2])
  })

  it('keeps the keys behind ⋯ open while Alt is held and letters are typed', () => {
    show()
    box().focus()
    tap('More keys')
    fireEvent.pointerDown(button('Alt'), { button: 0 })
    type('b')
    type('f')
    expect(box()).toHaveFocus()
    fireEvent.pointerUp(button('Alt'), { button: 0, isPrimary: true })
    expect(button('Alt')).toHaveAttribute('aria-pressed', 'false')
    type('x')
    expect(sent()).toEqual(['\x1bb', '\x1bf'])
    expect(box()).toHaveValue('x')
  })

  it('offers each agent’s shortcuts by name while Ctrl is armed', () => {
    const names = (harness: TerminalAgent['harness']) => {
      const view = show({ harness, idle: false })
      tap('Ctrl')
      const found = screen.getAllByRole('button', { name: /^Ctrl\+/ }).map((each) => each.getAttribute('aria-label'))
      view.unmount()
      return found
    }
    expect(names('claude')).toEqual(['Ctrl+C Interrupt', 'Ctrl+O Details', 'Ctrl+B Background', 'Ctrl+R History', 'Ctrl+J New line'])
    expect(names('codex')).toEqual(['Ctrl+C Interrupt', 'Ctrl+T Transcript', 'Ctrl+O Copy answer', 'Ctrl+J New line'])
    expect(names('shell')).toEqual(['Ctrl+C', 'Ctrl+D', 'Ctrl+Z', 'Ctrl+R', 'Ctrl+L'])
  })

  it('asks for a second tap before Ctrl+C reaches an idle Codex', () => {
    show({ harness: 'codex' })
    tap('Ctrl')
    tap('Ctrl+C Interrupt')
    expect(sent()).toEqual([])
    expect(notify).toHaveBeenCalledTimes(1)
    tap('Ctrl')
    tap('Ctrl+C Interrupt')
    expect(sent()).toEqual(['\x03'])
  })

  it('lets Ctrl+C through at once when Codex is not known to be idle', () => {
    show({ harness: 'codex', idle: false })
    tap('Ctrl')
    tap('Ctrl+C Interrupt')
    expect(sent()).toEqual(['\x03'])
    expect(notify).not.toHaveBeenCalled()
  })

  it('says Enter, Stop or Send, and Stop is Escape', () => {
    const { rerender } = show()
    tap('Enter')
    rerender(<Input agent={{ ...idle, harness: 'codex', working: true, idle: false }} />)
    tap('Stop')
    type('hello')
    expect(button('Send')).toBeInTheDocument()
    expect(sent()).toEqual(['\r', '\x1b'])
  })

  it('sends a message once, and a second tap right after is no Enter', () => {
    show()
    type('fix the test')
    tap('Send')
    expect(send).toHaveBeenCalledExactlyOnceWith('fix the test', expect.anything())
    expect(box()).toHaveValue('')
    tap('Enter')
    expect(sent()).toEqual([])
    act(() => void vi.advanceTimersByTime(AFTER_SEND_MS))
    tap('Enter')
    expect(sent()).toEqual(['\r'])
  })

  it('sends what a composing keyboard shows, and its late events bring nothing back', () => {
    show()
    const old = box()
    fireEvent.compositionStart(old)
    type('héllo')
    tap('Send')
    fireEvent.compositionEnd(old, { data: 'héllo' })
    fireEvent.change(old, { target: { value: 'héllo ' } })
    expect(send).toHaveBeenCalledExactlyOnceWith('héllo', expect.anything())
    expect(box()).toHaveValue('')
  })

  it('keeps a message that could not be sent, and takes back one that was lost', () => {
    show()
    send.mockReturnValueOnce(false)
    type('one')
    tap('Send')
    expect(box()).toHaveValue('one')
    tap('Send')
    const delivery = send.mock.calls[1][1] as Delivery
    expect(box()).toHaveValue('')
    act(() => delivery.onLost())
    expect(box()).toHaveValue('one')
    expect(returned).toHaveBeenCalled()
  })

  it('says how much is new to who reads further up', () => {
    show({}, true)
    expect(button(/3 new lines/)).toBeInTheDocument()
  })
})
