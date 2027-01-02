import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { usePolled } from '../hooks/usePolled'

beforeEach(() => vi.useFakeTimers())
afterEach(() => vi.useRealTimers())

it('asks again only after the last answer came, but at once for a change', async () => {
  const answers: ((text: string) => void)[] = []
  const load = vi.fn(() => new Promise<string>((resolve) => answers.push(resolve)))
  const { result, rerender } = renderHook(({ stamp }) => usePolled('a', stamp, 1000, load), { initialProps: { stamp: '1' } })
  await act(() => vi.advanceTimersByTimeAsync(5000))
  expect(load).toHaveBeenCalledTimes(1)
  await act(async () => answers[0]('one'))
  expect(result.current.data).toBe('one')
  await act(() => vi.advanceTimersByTimeAsync(1000))
  expect(load).toHaveBeenCalledTimes(2)
  rerender({ stamp: '2' })
  expect(load).toHaveBeenCalledTimes(3)
  await act(async () => answers[1]('late'))
  await act(() => vi.advanceTimersByTimeAsync(3000))
  expect(load).toHaveBeenCalledTimes(3)
  // An answer that never comes does not end the asking.
  await act(() => vi.advanceTimersByTimeAsync(60_000))
  expect(load).toHaveBeenCalledTimes(4)
})

it('keeps a saved value when a read requested before the save arrives late', async () => {
  let resolveRead = (_: string) => {}
  const load = () => new Promise<string>((resolve) => { resolveRead = resolve })
  const { result } = renderHook(() => usePolled('a', '1', 1000, load))
  act(() => result.current.setData('saved'))
  await act(async () => resolveRead('old'))
  expect(result.current.data).toBe('saved')
})
