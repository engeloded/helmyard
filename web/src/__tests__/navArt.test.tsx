import { renderHook, act } from '@testing-library/react'
import { afterEach, expect, it } from 'vitest'
import { useOverviewInSight } from '../components/scene/NavArt'
import { addPane, startWith } from '../lib/workspace/state'
import { setWorkspace } from '../lib/workspace/store'

afterEach(() => act(() => setWorkspace(startWith('/history'))))

it('takes the small lighthouse away on the Overview, also when another pane than the address shows it', () => {
  act(() => setWorkspace(startWith('/history')))
  const { result, rerender } = renderHook(({ path }) => useOverviewInSight(path), { initialProps: { path: '/history' } })
  expect(result.current).toBe(false)
  rerender({ path: '/' })
  expect(result.current).toBe(true)
  rerender({ path: '/history' })
  const one = startWith('/history')
  act(() => setWorkspace(addPane(one, '/', 'right', 2)))
  expect(result.current).toBe(true)
})
