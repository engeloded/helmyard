import { act, renderHook, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { chooseEditorFolder, getEditorFolder } from '../api/client'
import { useEditorFolder } from '../hooks/useEditorFolder'

vi.mock('../api/client', () => ({
  getEditorFolder: vi.fn((id: string) => Promise.resolve({ folder: `/w/${id}`, chosen: false, worktrees: [] })),
  chooseEditorFolder: vi.fn(),
}))
vi.mock('../routes/shellContext', () => ({ useShell: () => ({ toast: vi.fn() }) }))

describe('useEditorFolder', () => {
  it("leaves another session's folder alone when a choice is saved late", async () => {
    let saved = () => {}
    vi.mocked(chooseEditorFolder).mockReturnValueOnce(new Promise((done) => (saved = () => done({ folder: '/w/x', chosen: true, worktrees: [] }))))
    const hook = renderHook(({ id }) => useEditorFolder(id, '1', true), { initialProps: { id: 'a' } })
    await waitFor(() => expect(hook.result.current.data?.folder).toBe('/w/a'))
    act(() => hook.result.current.choose('/w/x'))
    hook.rerender({ id: 'b' })
    await waitFor(() => expect(hook.result.current.data?.folder).toBe('/w/b'))
    vi.mocked(getEditorFolder).mockClear()
    await act(async () => saved())
    expect(hook.result.current.data?.folder).toBe('/w/b')
    expect(getEditorFolder).not.toHaveBeenCalled()
  })
})
