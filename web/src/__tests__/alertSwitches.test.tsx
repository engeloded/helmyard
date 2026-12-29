import { beforeEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { AlertSwitches } from '../components/advanced/AlertSwitches'
import { useAlertSwitches } from '../hooks/useAlertSwitches'
import type { AlertKind, AlertSwitch } from '../api/types'

const api = vi.hoisted(() => ({ get: vi.fn(), set: vi.fn() }))
vi.mock('../api/client', () => ({ getAlertSwitches: api.get, setAlertSwitch: api.set }))

const KINDS: AlertKind[] = ['question', 'dialog', 'plan', 'message', 'limit', 'undelivered']
const listOf = (...off: AlertKind[]): AlertSwitch[] => KINDS.map((kind) => ({ kind, on: !off.includes(kind) }))

function Harness({ active = true }: { active?: boolean }) {
  return <AlertSwitches {...useAlertSwitches(active)} />
}

/** A call that is answered by hand. */
function held() {
  let answer!: (list: AlertSwitch[]) => void
  let refuse!: (error: Error) => void
  const promise = new Promise<AlertSwitch[]>((resolve, reject) => {
    answer = resolve
    refuse = reject
  })
  return { promise, answer: (list: AlertSwitch[]) => act(async () => answer(list)), refuse: (error: Error) => act(async () => refuse(error)) }
}

const toggle = (name: string) => screen.getByRole('switch', { name })

beforeEach(() => {
  api.get.mockReset().mockResolvedValue(listOf())
  api.set.mockReset()
})

describe('AlertSwitches', () => {
  it('lists each kind with its label and what it is', async () => {
    api.get.mockResolvedValue(listOf('plan'))
    render(<Harness />)
    expect(await screen.findByRole('switch', { name: 'Questions' })).toBeChecked()
    expect(screen.getAllByRole('switch').map((one) => one.getAttribute('aria-label'))).toEqual(['Questions', 'Permission requests', 'Plans', 'Finished turns', 'Usage limits', 'Lost messages'])
    expect(toggle('Plans')).not.toBeChecked()
    expect(toggle('Lost messages')).toHaveAccessibleDescription('A message between sessions did not arrive')
    expect(screen.getByText('Counts at once, on every channel. Home still shows what waits.')).toBeInTheDocument()
  })

  it('leaves out a kind that it has no words for', async () => {
    api.get.mockResolvedValue([...listOf(), { kind: 'newer' as AlertKind, on: true }])
    render(<Harness />)
    expect(await screen.findAllByRole('switch')).toHaveLength(6)
  })

  it('does not read before it is looked at', () => {
    render(<Harness active={false} />)
    expect(api.get).not.toHaveBeenCalled()
  })

  it('says when the choice cannot be read', async () => {
    api.get.mockRejectedValue(new Error('no'))
    render(<Harness />)
    expect(await screen.findByRole('alert')).toHaveTextContent('The choice of alerts could not be read')
    expect(screen.queryByRole('switch')).toBeNull()
  })

  it('changes at once, and takes the daemon’s list as the answer', async () => {
    const call = held()
    api.set.mockReturnValue(call.promise)
    render(<Harness />)
    fireEvent.click(await screen.findByRole('switch', { name: 'Questions' }))
    expect(toggle('Questions')).not.toBeChecked()
    await waitFor(() => expect(api.set).toHaveBeenCalledWith('question', false))
    await call.answer(listOf('question', 'limit'))
    expect(toggle('Usage limits')).not.toBeChecked()
  })

  it('puts the switch back when it could not be set, and says so', async () => {
    api.set.mockRejectedValue(new Error('the daemon stops'))
    render(<Harness />)
    fireEvent.click(await screen.findByRole('switch', { name: 'Plans' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('the daemon stops')
    expect(toggle('Plans')).toBeChecked()
  })

  it('counts only the latest answer of two quick changes', async () => {
    const first = held()
    const second = held()
    api.set.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise)
    render(<Harness />)
    fireEvent.click(await screen.findByRole('switch', { name: 'Questions' }))
    fireEvent.click(toggle('Plans'))
    await first.answer(listOf('question'))
    expect(toggle('Plans')).not.toBeChecked()
    await second.answer(listOf('question', 'plan'))
    expect(toggle('Questions')).not.toBeChecked()
    expect(toggle('Plans')).not.toBeChecked()
  })

  it('puts back only the one that failed', async () => {
    const first = held()
    const second = held()
    api.set.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise)
    render(<Harness />)
    fireEvent.click(await screen.findByRole('switch', { name: 'Questions' }))
    fireEvent.click(toggle('Plans'))
    await first.refuse(new Error('no'))
    expect(toggle('Questions')).toBeChecked()
    expect(toggle('Plans')).not.toBeChecked()
    await second.answer(listOf('plan'))
    expect(toggle('Questions')).toBeChecked()
    expect(toggle('Plans')).not.toBeChecked()
  })

  it('is the same in every place that shows it', async () => {
    api.set.mockResolvedValue(listOf('plan'))
    render(<><Harness /><Harness active={false} /></>)
    await waitFor(() => expect(screen.getAllByRole('switch', { name: 'Plans' })).toHaveLength(2))
    fireEvent.click(screen.getAllByRole('switch', { name: 'Plans' })[0])
    for (const one of screen.getAllByRole('switch', { name: 'Plans' })) expect(one).not.toBeChecked()
  })

  it('goes back to what the daemon has when the second of two changes fails', async () => {
    const first = held()
    const second = held()
    api.set.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise)
    render(<Harness />)
    fireEvent.click(await screen.findByRole('switch', { name: 'Plans' }))
    fireEvent.click(toggle('Plans'))
    expect(toggle('Plans')).toBeChecked()
    await first.answer(listOf('plan'))
    await second.refuse(new Error('no'))
    expect(toggle('Plans')).not.toBeChecked()
    expect(screen.getByRole('alert')).toHaveTextContent('no')
  })
})
