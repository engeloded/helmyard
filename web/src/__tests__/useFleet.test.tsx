import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { useFleet } from '../hooks/useFleet'
import { make, snapshotOf } from './homeWorld'

const { getServers, createServerWebSocket, reconnectServer } = vi.hoisted(() => ({ getServers: vi.fn(), createServerWebSocket: vi.fn(), reconnectServer: vi.fn() }))
vi.mock('../api/client', () => ({ getServers, createServerWebSocket, reconnectServer }))

const list = (state: string) => ({ self: { name: 'laptop' }, items: [{ key: 'kf3x9a', name: 'my-vm', address: 'my-vm', state }] })
const own = snapshotOf([make({ id: 'a' })])
const there = snapshotOf([make({ id: 'kf3x9a~b' })])
const sockets: { onclose: (() => void) | null; close: ReturnType<typeof vi.fn> }[] = []

beforeEach(() => {
  sockets.length = 0
  getServers.mockReset()
  createServerWebSocket.mockReset().mockImplementation(() => {
    const socket = { onclose: null, close: vi.fn() }
    sockets.push(socket)
    return socket
  })
})
afterEach(() => vi.useRealTimers())

const ids = (fleet: ReturnType<typeof useFleet>) => fleet.snapshot?.sessions.map((s) => s.id)

it('opens nothing without other servers, and passes the list on as it is', async () => {
  getServers.mockResolvedValue({ self: { name: 'laptop' }, items: [] })
  const { result } = renderHook(() => useFleet(own))
  await waitFor(() => expect(result.current.selfName).toBe('laptop'))
  expect(result.current.snapshot).toBe(own)
  expect(createServerWebSocket).not.toHaveBeenCalled()
})

it('looks more often while one is away', async () => {
  vi.useFakeTimers()
  getServers.mockResolvedValue(list('offline'))
  const { result } = renderHook(() => useFleet(own))
  await act(() => vi.advanceTimersByTimeAsync(0))
  getServers.mockResolvedValue(list('online'))
  await act(() => vi.advanceTimersByTimeAsync(3_000))
  expect(result.current.servers?.[0].state).toBe('online')
  const before = getServers.mock.calls.length
  await act(() => vi.advanceTimersByTimeAsync(9_000))
  expect(getServers.mock.calls.length).toBe(before)
})

it('adds what runs there, and keeps it while the server is away', async () => {
  getServers.mockResolvedValue(list('online'))
  const { result, unmount } = renderHook(() => useFleet(own))
  await waitFor(() => expect(createServerWebSocket).toHaveBeenCalledWith('kf3x9a', expect.any(Function)))
  act(() => createServerWebSocket.mock.calls[0][1](there))
  expect(ids(result.current)).toEqual(['a', 'kf3x9a~b'])
  getServers.mockResolvedValue(list('offline'))
  act(() => sockets[0].onclose!())
  await waitFor(() => expect(result.current.servers?.[0]?.state).toBe('offline'))
  expect(ids(result.current)).toEqual(['a', 'kf3x9a~b'])
  unmount()
  expect(sockets[0].onclose).toBeNull()
})

it('drops the sessions of a server that was removed', async () => {
  getServers.mockResolvedValue(list('online'))
  const { result } = renderHook(() => useFleet(own))
  await waitFor(() => expect(sockets).toHaveLength(1))
  act(() => createServerWebSocket.mock.calls[0][1](there))
  getServers.mockResolvedValue({ self: { name: 'laptop' }, items: [] })
  act(() => sockets[0].onclose!())
  await waitFor(() => expect(ids(result.current)).toEqual(['a']))
})

it('connects again after a lost link', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true })
  getServers.mockResolvedValue(list('online'))
  renderHook(() => useFleet(own))
  await waitFor(() => expect(sockets).toHaveLength(1))
  act(() => sockets[0].onclose!())
  await act(() => vi.advanceTimersByTimeAsync(1_100))
  expect(sockets).toHaveLength(2)
})

it('keeps what it had when a list makes no sense, and says so until the next one', async () => {
  getServers.mockResolvedValue(list('online'))
  const { result } = renderHook(() => useFleet(own))
  await waitFor(() => expect(sockets).toHaveLength(1))
  const send = createServerWebSocket.mock.calls[0][1]
  act(() => send(there))
  act(() => send(null))
  expect(ids(result.current)).toEqual(['a', 'kf3x9a~b'])
  expect(result.current.servers?.[0]?.garbled).toBe(true)
  act(() => send(there))
  expect(result.current.servers?.[0]?.garbled).toBeUndefined()
})

it('says nothing of the servers until they are known, and then whose list has been here', async () => {
  getServers.mockResolvedValue(list('online'))
  const { result } = renderHook(() => useFleet(own))
  expect(result.current.servers).toBeUndefined()
  await waitFor(() => expect(result.current.servers?.[0]).toMatchObject({ key: 'kf3x9a', listed: false }))
  act(() => createServerWebSocket.mock.calls[0][1]({ ...there, left_out: 2 }))
  expect(result.current.servers?.[0]).toMatchObject({ listed: true, left_out: 2 })
})

it('tries a server again and then looks how it went, also when that failed', async () => {
  getServers.mockResolvedValue(list('offline'))
  reconnectServer.mockRejectedValue(new Error('no'))
  const { result } = renderHook(() => useFleet(own))
  await waitFor(() => expect(result.current.servers).toHaveLength(1))
  getServers.mockResolvedValue(list('connecting'))
  act(() => result.current.retryServer('kf3x9a'))
  expect(reconnectServer).toHaveBeenCalledWith('kf3x9a')
  await waitFor(() => expect(result.current.servers?.[0].state).toBe('connecting'))
})
