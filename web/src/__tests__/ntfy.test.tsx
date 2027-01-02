import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { NtfySettings } from '../components/setup/Ntfy'
import { powersOf } from '../lib/config/formPlan'
import { readConfig } from '../lib/config/configText'
import { linkBase, randomTopic } from '../lib/ntfy'

const api = vi.hoisted(() => ({ testNtfy: vi.fn() }))
vi.mock('../api/client', () => api)
beforeEach(() => api.testNtfy.mockReset())

const ON = 'alerts:\n  ntfy:\n    enabled: true\n    topic: abc\n'
const show = (text: string, edit = vi.fn()) => render(<NtfySettings text={text} root={readConfig(text)!} edit={edit} />)

describe('ntfy', () => {
  it('suggests a long topic that is new each time', () => {
    expect(randomTopic()).toMatch(/^sessionbay-[a-z2-7]{26}$/)
    expect(randomTopic()).not.toBe(randomTopic())
  })

  it('takes the address of links as the daemon does', () => {
    expect(linkBase('https://a.example/', ['https://b.example'], 'https://r.example', '127.0.0.1:7171')).toEqual({ base: 'https://a.example', from: 'Address in links' })
    expect(linkBase('', ['https://b.example'], 'https://r.example', '127.0.0.1:7171')).toEqual({ base: 'https://b.example', from: 'the first of Other addresses' })
    expect(linkBase('', [], 'https://r.example', '127.0.0.1:7171')).toEqual({ base: 'https://r.example', from: 'the address of Remote access' })
    expect(linkBase('', [], '', '127.0.0.1:7171')).toEqual({ base: 'http://127.0.0.1:7171', from: 'the listen address' })
  })

  it('is offered on the Settings page only while it is on', () => {
    show('theme:\n  palette: iris\n')
    expect(screen.queryByRole('button', { name: 'Send test' })).toBeNull()
  })

  it('sends a test with the text as it stands and says how it went', async () => {
    api.testNtfy.mockResolvedValueOnce(undefined).mockRejectedValueOnce(new Error('ntfy: the server answered 403'))
    show(ON)
    expect(screen.getByText(/the listen address/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Send test' }))
    expect(await screen.findByText(/Sent/)).toBeInTheDocument()
    expect(api.testNtfy).toHaveBeenCalledWith(ON)
    fireEvent.click(screen.getByRole('button', { name: 'Send test' }))
    expect(await screen.findByText('ntfy: the server answered 403')).toBeInTheDocument()
  })

  it('writes a random topic into the file', () => {
    const edit = vi.fn()
    show(ON, edit)
    fireEvent.click(screen.getByRole('button', { name: 'Use a random topic' }))
    expect(edit.mock.calls[0][0](ON)).toMatch(/topic: sessionbay-[a-z2-7]{26}/)
  })

  it('is listed among what a save lets reach out', () => {
    const settings = { agents: [], shell: ['sh'], tasks: { token: null }, permissions: 'ask' as const, allowed_origins: [], alerts: { ntfy: { enabled: true, server: 'https://n.example', topic: 't', token_env: 'N', include_text: true } } }
    expect(powersOf(settings).map((p) => p.is)).toEqual(expect.arrayContaining(['https://n.example/t', 'the variable N']))
  })
})
