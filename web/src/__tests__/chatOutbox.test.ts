import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { APIError, type ChatSent } from '@/api/types'
import { MAX_PHOTOS, Outbox } from '@/components/chat/chatOutbox'

const api = vi.hoisted(() => ({ sendChatMessage: vi.fn(), editChatMessage: vi.fn(), getChatMessage: vi.fn(), uploadChatPhoto: vi.fn(), askChatAgent: vi.fn(), getChatResult: vi.fn(), forgetChatResult: vi.fn() }))
vi.mock('@/api/client', () => api)

const pass = (ms: number) => vi.advanceTimersByTimeAsync(ms)
const sent = (outcome: ChatSent['outcome'], more: Partial<ChatSent> = {}): ChatSent => ({ id: 'x', outcome, ...more })
const lost = () => new TypeError('Failed to fetch')
const unknown = () => new APIError('no such message', 404, {})
const ID = expect.stringMatching(/^[0-9a-f]{32}$/)
const picture = () => new File(['x'], 'a.png', { type: 'image/png' })

/** An outbox with this text written in it. */
const written = (text: string, id = 's1') => {
  const box = new Outbox(id)
  box.write(text)
  return box
}

beforeEach(() => {
  vi.useFakeTimers()
  Object.values(api).forEach((f) => f.mockReset())
  api.forgetChatResult.mockResolvedValue(undefined)
  localStorage.clear()
})
afterEach(() => vi.useRealTimers())

describe('a draft', () => {
  it('stays with its session, also after a reload', async () => {
    api.uploadChatPhoto.mockResolvedValue('p.png')
    const box = written('one\ntwo')
    await box.addPhotos([picture()])
    written('other', 's2')
    expect(new Outbox('s1').get()).toMatchObject({ text: 'one\ntwo', photos: ['p.png'] })
    expect(new Outbox('s2').get().text).toBe('other')
  })

  it('is kept for the last sessions only', () => {
    for (let n = 0; n < 60; n++) written('x', `s${n}`)
    expect(localStorage).toHaveLength(50)
    expect(new Outbox('s59').get().text).toBe('x')
  })

  it('survives a broken store', () => {
    localStorage.setItem('sessionbay-chat-draft:s1', '{"text')
    expect(new Outbox('s1').get().text).toBe('')
  })
})

describe('sending', () => {
  it('restores the exact text and photos when submission stopped before the send key', async () => {
    api.uploadChatPhoto.mockResolvedValue('p.png')
    api.sendChatMessage.mockResolvedValue({
      id: 'x', outcome: 'refused', reason: 'not-submitted', detail: 'Could not save the image.',
    })
    const text = '  look at this\n  please  '
    const box = written(text)
    await box.addPhotos([picture()])
    await box.send()
    expect(box.get()).toMatchObject({
      text, photos: ['p.png'], outgoing: undefined,
      notice: { text: 'Could not save the image. Your message was not sent.' },
    })
  })

  it('sends once and empties the box', async () => {
    api.sendChatMessage.mockResolvedValue(sent('delivered'))
    const box = written(' hi\r\nyou\u0007 ')
    void box.send()
    void box.send()
    await pass(0)
    expect(api.sendChatMessage).toHaveBeenCalledOnce()
    expect(api.sendChatMessage).toHaveBeenCalledWith('s1', { id: expect.stringMatching(/^[0-9a-f]{32}$/), text: 'hi\nyou', photos: [] })
    expect(box.get()).toMatchObject({ text: '', outgoing: undefined, notice: null })
    expect(localStorage).toHaveLength(0)
  })

  it('restores whitespace in a photo-only draft exactly', async () => {
    api.uploadChatPhoto.mockResolvedValue('p.png')
    api.sendChatMessage.mockResolvedValue({ id: 'x', outcome: 'refused', reason: 'not-submitted' })
    const box = written('  \n ')
    await box.addPhotos([picture()])
    await box.send()
    expect(box.get()).toMatchObject({ text: '  \n ', photos: ['p.png'], outgoing: undefined })
  })

  it.each(['draft', 'preflight'] as const)('preserves the exact draft after %s refuses it', async (source) => {
    if (source === 'draft') api.sendChatMessage.mockResolvedValue(sent('refused', { reason: 'draft' }))
    else api.sendChatMessage.mockRejectedValue(new APIError('Invalid request', 400, {}))
    const box = written('  keep this  ')
    await box.send()
    expect(box.get()).toMatchObject({ text: '  keep this  ', outgoing: undefined })
  })

  it('preserves a newer draft when no terminal error can be read', async () => {
    api.sendChatMessage.mockResolvedValue({ id: 'x', outcome: 'refused', reason: 'not-submitted' })
    const box = written('  first')
    void box.send()
    box.write('newer')
    await pass(0)
    expect(box.get()).toMatchObject({
      text: '  first\n\nnewer', outgoing: undefined,
      notice: { text: expect.stringContaining('Your message was not sent.') },
    })
  })

  it('gives the text back with the reason when the agent cannot take it', async () => {
    api.sendChatMessage.mockResolvedValue(sent('refused', { reason: 'draft' }))
    const box = written('hi')
    void box.send()
    box.write('and more')
    await pass(0)
    expect(box.get().text).toBe('hi\n\nand more')
    expect(box.get().notice?.text).toMatch(/holds text that was not sent/)
    expect(box.get().outgoing).toBeUndefined()
  })

  it.each([
    ['subagent', 'Terminal shows a subagent. Go back to the main agent there, then send.'],
    ['side-pane', 'Terminal is in the pane beside the conversation. Leave it there, then send.'],
  ] as const)('keeps the text when Terminal is in a %s, and points there', async (reason, text) => {
    api.sendChatMessage.mockResolvedValue(sent('refused', { reason }))
    const box = written('hi')
    void box.send()
    await pass(0)
    expect(box.get()).toMatchObject({ text: 'hi', outgoing: undefined, notice: { text, inTerminal: true } })
  })

  it('gives the text back without the photo that is gone', async () => {
    api.sendChatMessage.mockRejectedValue(new APIError('A photo is no longer stored. Add it again.', 410, { photo: 'a.png' }))
    api.uploadChatPhoto.mockResolvedValueOnce('a.png').mockResolvedValueOnce('b.png')
    const box = written('hi')
    await box.addPhotos([picture(), picture()])
    await box.send()
    expect(box.get()).toMatchObject({ text: 'hi', photos: ['b.png'], notice: { text: 'A photo is no longer stored. Add it again.' } })
  })

  it('says what became of a command', async () => {
    api.sendChatMessage.mockResolvedValueOnce(sent('delivered')).mockResolvedValueOnce(sent('delivered', { opened_menu: true }))
    const box = written('/compact now')
    await box.send()
    expect(box.get()).toMatchObject({ commandConfirmation: { text: '/compact was sent.', calm: true }, menu: null })
    box.write('/model')
    await box.send()
    expect(box.get()).toMatchObject({ notice: null, commandConfirmation: undefined, menu: '/model' })
  })

  it('gives a second confirmation its own timeout and keeps a later warning', async () => {
    api.sendChatMessage.mockResolvedValue(sent('delivered'))
    const box = written('/compact')
    await box.send()
    await pass(2000)
    box.write('/compact')
    await box.send()
    await pass(1000)
    expect(box.get().commandConfirmation?.text).toBe('/compact was sent.')
    const warning = { text: 'The connection was lost.' }
    box.say(warning)
    await pass(3000)
    expect(box.get().notice).toBe(warning)
    expect(box.get().commandConfirmation).toBeUndefined()
  })
})

describe('an answer that is lost', () => {
  it('asks what became of the message, and never sends it again by itself', async () => {
    api.sendChatMessage.mockRejectedValue(lost())
    api.getChatMessage.mockRejectedValueOnce(lost()).mockResolvedValueOnce(sent('unconfirmed')).mockResolvedValue(sent('delivered'))
    const box = written('hi')
    await box.send()
    await pass(1000)
    expect(box.get().outgoing?.state).toBe('sending')
    await pass(4000)
    expect(box.get()).toMatchObject({ text: '', outgoing: undefined })
    expect(api.sendChatMessage).toHaveBeenCalledOnce()
  })

  it('gives back what never arrived, and the same message keeps its id', async () => {
    api.sendChatMessage.mockRejectedValueOnce(lost()).mockResolvedValue(sent('delivered'))
    api.getChatMessage.mockRejectedValue(unknown())
    const box = written('hi')
    await box.send()
    await pass(2000)
    expect(box.get()).toMatchObject({ text: 'hi', outgoing: undefined, notice: { text: expect.stringMatching(/did not arrive/) } })
    await new Outbox('s1').send()
    const [first, second] = api.sendChatMessage.mock.calls.map(([, message]) => message)
    expect(second).toEqual(first)
  })

  it('has a new id when the message was changed', async () => {
    api.sendChatMessage.mockRejectedValueOnce(lost()).mockResolvedValue(sent('delivered'))
    api.getChatMessage.mockRejectedValue(unknown())
    const box = written('hi')
    await box.send()
    await pass(2000)
    box.write('hi you')
    await box.send()
    expect(api.sendChatMessage.mock.calls[1][1].id).not.toBe(api.sendChatMessage.mock.calls[0][1].id)
  })

  it('goes on asking after a reload', async () => {
    api.sendChatMessage.mockReturnValue(new Promise(() => {}))
    void written('hi').send()
    api.getChatMessage.mockResolvedValue(sent('delivered'))
    const reloaded = new Outbox('s1')
    expect(reloaded.get().outgoing).toMatchObject({ text: 'hi', state: 'sending' })
    await pass(0)
    expect(reloaded.get().outgoing).toBeUndefined()
    expect(api.sendChatMessage).toHaveBeenCalledOnce()
  })

  it('does not say Sending for ever, but takes a late answer', async () => {
    api.sendChatMessage.mockRejectedValue(lost())
    api.getChatMessage.mockRejectedValue(lost())
    const box = written('hi')
    await box.send()
    await pass(50_000)
    expect(box.get().outgoing?.state).toBe('unsure')
    api.getChatMessage.mockResolvedValue(sent('delivered'))
    await pass(2000)
    expect(box.get().outgoing).toBeUndefined()
  })
})

describe('a message nobody could confirm', () => {
  const unsure = async (after?: number) => {
    api.sendChatMessage.mockResolvedValue(sent('unconfirmed'))
    const box = written('go  on')
    await box.send(after)
    expect(box.get()).toMatchObject({ text: '', outgoing: { text: 'go  on', state: 'unsure' } })
    return box
  }

  it('asks the daemon about a message with photos once the conversation has a newer one', async () => {
    api.sendChatMessage.mockResolvedValue(sent('unconfirmed'))
    api.uploadChatPhoto.mockResolvedValue('p.png')
    const box = written('  caption  ')
    await box.addPhotos([picture()])
    await box.send(1000)
    api.getChatMessage.mockResolvedValue(sent('unconfirmed'))
    box.seen('anything', 2000)
    box.seen('anything', 2000)
    await pass(0)
    expect(api.getChatMessage).toHaveBeenCalledOnce()
    expect(box.get().outgoing?.state).toBe('unsure')
    api.getChatMessage.mockResolvedValue(sent('delivered'))
    box.seen('caption', 3000)
    await pass(0)
    expect(box.get()).toMatchObject({ text: '', photos: [], outgoing: undefined })
  })

  it('shows the reported error while preserving an uncertain draft', async () => {
    api.sendChatMessage.mockResolvedValue(sent('unconfirmed', { detail: 'The input could not be read.' }))
    const box = written('hello')
    await box.send()
    expect(box.get()).toMatchObject({
      text: '', outgoing: { state: 'unsure', text: 'hello' },
      notice: { text: 'The input could not be read.' },
    })
  })

  it('blocks the next one until the user decides', async () => {
    const box = await unsure()
    box.write('next')
    await box.send()
    expect(api.sendChatMessage).toHaveBeenCalledOnce()
    box.edit()
    expect(box.get()).toMatchObject({ text: 'go  on\n\nnext', outgoing: undefined })
  })

  it('does not ask about one from before, and keeps the doubt when the look fails', async () => {
    const box = await unsure(1000)
    box.seen('go on', 1000)
    expect(api.getChatMessage).not.toHaveBeenCalled()
    api.getChatMessage.mockRejectedValue(new TypeError('network'))
    box.seen('go on', 2000)
    await pass(0)
    expect(box.get().outgoing?.state).toBe('unsure')
    api.getChatMessage.mockResolvedValue(sent('delivered'))
    box.seen('go on', 2000)
    await pass(0)
    expect(box.get().outgoing).toBeUndefined()
  })

  it('takes the reported error away with the doubt, and asks once for all that was read', async () => {
    api.sendChatMessage.mockResolvedValue(sent('unconfirmed', { detail: 'The input could not be read.' }))
    const box = written('hello')
    await box.send()
    api.getChatMessage.mockResolvedValue(sent('delivered'))
    for (const at of [1000, 2000, 3000]) box.seen('hello', at)
    await pass(0)
    expect(api.getChatMessage).toHaveBeenCalledOnce()
    expect(box.get()).toMatchObject({ outgoing: undefined, notice: null })
  })
})

describe('two tabs', () => {
  /** What the browser tells the other tabs. */
  const changed = (id = 's1') => window.dispatchEvent(new StorageEvent('storage', { key: `sessionbay-chat-draft:${id}` }))

  it('do not keep a draft that the other one sent', async () => {
    api.sendChatMessage.mockResolvedValue(sent('delivered'))
    const one = written('fix it')
    const two = new Outbox('s1')
    expect(two.get().text).toBe('fix it')
    await one.send()
    changed()
    expect(two.get()).toMatchObject({ text: '', outgoing: undefined })
    two.write('next')
    changed('s2')
    expect(two.get().text).toBe('next')
  })

  it('do not lose the message of the other one', async () => {
    api.sendChatMessage.mockReturnValue(new Promise(() => {}))
    api.getChatMessage.mockResolvedValue(sent('unconfirmed'))
    const two = new Outbox('s1')
    void written('fix it').send()
    changed()
    expect(two.get().outgoing).toMatchObject({ text: 'fix it', state: 'sending' })
    two.write('next')
    expect(new Outbox('s1').get()).toMatchObject({ text: 'next', outgoing: { text: 'fix it' } })
    await two.send()
    expect(api.sendChatMessage).toHaveBeenCalledTimes(1)
    await pass(50_000)
    expect(two.get().outgoing?.state).toBe('unsure') // the tab that sent it is gone
  })

  it('leave it to the one that sends to learn what came of it', async () => {
    let answer = (_: ChatSent) => {}
    api.sendChatMessage.mockReturnValue(new Promise((done) => (answer = done)))
    const one = written('/model')
    void one.send()
    localStorage.removeItem('sessionbay-chat-draft:s1')
    changed()
    answer(sent('delivered', { opened_menu: true }))
    await pass(0)
    expect(one.get()).toMatchObject({ outgoing: undefined, menu: '/model' })
  })

  it('do not erase what the other one asked of the agent', async () => {
    let answer = (_: ChatSent) => {}
    let back = (_: object) => {}
    api.sendChatMessage.mockReturnValue(new Promise((done) => (answer = done)))
    api.askChatAgent.mockReturnValue(new Promise((done) => (back = done)))
    const [one, two] = [written('next'), new Outbox('s1')]
    const stored = () => new Outbox('s1').get().pending
    void one.send()
    changed()
    void two.ask('back')
    const { pending } = two.get()
    expect(pending?.ask).toBe('back')
    // The first writes before it hears of that, and after.
    one.write('and then')
    changed()
    expect(two.get().pending).toEqual(pending)
    expect(one.get().pending).toEqual(pending)
    answer(sent('delivered'))
    await pass(0)
    changed()
    api.getChatResult.mockReturnValue(new Promise(() => {}))
    expect(stored()).toEqual(pending)
    back({ outcome: 'done', returned: [{ text: 'earlier', photos: [] }] })
    await pass(0)
    changed()
    expect(two.get()).toMatchObject({ pending: undefined, text: 'earlier\n\nand then' })
    one.write('earlier')
    expect(stored()).toBeUndefined()
  })
})

describe('a message that the agent gave back', () => {
  it.each([
    ['can never be read', () => new APIError('damaged', 500, { error: 'damaged' }), true],
    ['nobody can ask for', lost, false],
    ['needs the token again', () => new APIError('token', 401, { error: 'token' }), false],
  ])('is waited for as long as it can come: one that %s', async (_, failure, givesUp) => {
    localStorage.setItem('sessionbay-chat-draft:s1', JSON.stringify({ text: 'new', queued: [{ text: 'mine', photos: [] }], pending: { id: 'a'.repeat(32), ask: 'back' } }))
    api.getChatResult.mockImplementation(() => Promise.reject(failure()))
    const box = new Outbox('s1') // the page was loaded anew
    await pass(26_000)
    expect(box.get().pending).toBeDefined()
    await pass(8_000)
    if (givesUp) {
      expect(box.get()).toMatchObject({ pending: undefined, text: 'mine\n\nnew' })
      expect(box.get().notice?.text).toContain('does not know whether the agent has read this')
    } else {
      await pass(300_000)
      expect(box.get()).toMatchObject({ pending: { ask: 'back' }, text: 'new' })
    }
  })

  it.each([401, 500])('is still fetched after a %s', async (status) => {
    api.askChatAgent.mockRejectedValue(lost())
    api.getChatResult.mockRejectedValue(new APIError('not now', status, { error: 'not now' }))
    const box = written('')
    void box.ask('back')
    await pass(10_000)
    expect(box.get().pending).toBeDefined()
    expect(box.get().notice?.text).toBe('What came back from the agent could not be read: not now Trying again…')
    expect(new Outbox('s1').get().pending).toBeDefined()
    api.getChatResult.mockResolvedValue({ outcome: 'done', returned: [{ text: 'fix it', photos: [] }] })
    await pass(2000)
    expect(box.get()).toMatchObject({ text: 'fix it', pending: undefined })
  })

  it('says when some of it is still in the terminal', async () => {
    const box = written('and this')
    api.askChatAgent.mockResolvedValue({ outcome: 'stopped', returned: [{ text: 'fix it', photos: [] }], left: true })
    await box.ask('stop')
    expect(box.get().text).toBe('fix it\n\nand this')
    expect(box.get().notice?.text).toContain('still in the message box in Terminal')
    expect(box.get().notice?.calm).toBeFalsy()
  })
})

describe('a message that the agent queued', () => {
  const queued = async (text = 'later', now = false) => {
    api.sendChatMessage.mockResolvedValue(sent('delivered', { queued: true }))
    const box = written(text)
    await box.send(undefined, now)
    return box
  }

  it('is on its way until the conversation shows it, and is known until the agent read it', async () => {
    const box = await queued()
    expect(box.get().outgoing).toMatchObject({ text: 'later', state: 'queued' })
    box.queueRead([]) // read before it was queued
    box.queueRead(null)
    expect(box.get().outgoing).toBeDefined()
    box.queueRead(['later'])
    expect(box.get()).toMatchObject({ outgoing: undefined, queued: [{ text: 'later', photos: [] }] })
    // After a reload nobody knows at first what is queued.
    const again = new Outbox('s1')
    again.queueRead(null)
    expect(again.known()).toEqual([{ text: 'later', photos: [] }])
    box.queueRead([])
    expect(box.known()).toEqual([])
  })

  it('does not wait for a conversation that never shows it', async () => {
    const box = await queued()
    await pass(3000)
    expect(box.get().outgoing).toBeUndefined()
    // Nor does a page that was loaded anew.
    await queued('more')
    expect(new Outbox('s1').get().outgoing).toBeUndefined()
  })

  it('comes back with its photos, before what was written since', async () => {
    const box = await queued()
    box.write('next')
    api.askChatAgent.mockResolvedValue({ outcome: 'done', returned: [{ text: 'a', photos: ['p.png'] }, { text: 'later', photos: [] }] })
    const taking = box.ask('back')
    void box.ask('send')
    expect(box.get().pending?.ask).toBe('back')
    await taking
    expect(api.askChatAgent).toHaveBeenCalledExactlyOnceWith('s1', ID, 'back', [{ text: 'later', photos: [] }])
    expect(box.get()).toMatchObject({ text: 'a\n\nlater\n\nnext', photos: ['p.png'], pending: undefined, outgoing: undefined })
    expect(box.get().notice?.calm).toBe(true)
  })

  it('is read at once when it was sent so', async () => {
    api.askChatAgent.mockResolvedValue({ outcome: 'done', returned: [] })
    const box = await queued('stop that', true)
    await pass(0)
    expect(api.askChatAgent).toHaveBeenCalledExactlyOnceWith('s1', ID, 'send', [{ text: 'stop that', photos: [] }])
    expect(box.get()).toMatchObject({ text: '', pending: undefined, notice: null })
  })

  it.each([
    [{ outcome: 'done', returned: [] }, /read this already/],
    [{ outcome: 'refused', reason: 'queue', returned: [] }, /cannot read the queued messages in full/],
    [{ outcome: 'refused', reason: 'draft', returned: [] }, /message box in Terminal holds text/],
    [{ outcome: 'unconfirmed', returned: [] }, /not known whether/],
    [{ outcome: 'unconfirmed', returned: [], left: true }, /^Some text is still in the message box/],
    [new APIError('The daemon could not do that.', 500, {}), /could not do that/],
  ])('says what became of taking it back: %j', async (answer, text) => {
    const box = await queued()
    api.askChatAgent.mockImplementation(async () => {
      if (answer instanceof Error) throw answer
      return answer
    })
    await box.ask('back')
    expect(box.get().notice?.text).toMatch(text)
    expect(box.get().pending).toBeUndefined()
  })
})

describe('a result that the connection lost', () => {
  const asked = async (ask: 'stop' | 'back' = 'back') => {
    api.sendChatMessage.mockResolvedValue(sent('delivered', { queued: true }))
    const box = written('later')
    await box.send()
    box.queueRead(['later'])
    api.askChatAgent.mockRejectedValue(lost())
    api.getChatResult.mockRejectedValue(lost())
    void box.ask(ask)
    await pass(0)
    return box
  }
  const back = { outcome: 'done', returned: [{ text: 'later', photos: [] }] }

  it.each(['back', 'stop'] as const)('is asked for until it is here, and nothing is lost meanwhile: %s', async (ask) => {
    const box = await asked(ask)
    expect(box.get().notice?.text).toMatch(/Trying again/)
    box.queueRead([]) // the agent's queue is empty by now
    expect(box.known()).toEqual([{ text: 'later', photos: [] }])
    expect(api.forgetChatResult).not.toHaveBeenCalled()
    api.getChatResult.mockResolvedValue(back)
    await pass(2000)
    expect(box.get()).toMatchObject({ text: 'later', queued: undefined, pending: undefined })
    expect(api.askChatAgent).toHaveBeenCalledOnce()
    expect(api.forgetChatResult).toHaveBeenCalledExactlyOnceWith('s1', ID)
    expect(new Outbox('s1').get().text).toBe('later')
    expect(api.getChatResult).toHaveBeenCalledTimes(2)
  })

  it('is asked for after a reload', async () => {
    await asked()
    api.getChatResult.mockReset().mockResolvedValue(back)
    const again = new Outbox('s1')
    await pass(0)
    expect(again.get()).toMatchObject({ text: 'later', pending: undefined })
  })

  it('was never there when the request did not arrive', async () => {
    const box = await asked()
    api.getChatResult.mockRejectedValue(unknown())
    await pass(4000)
    expect(box.get()).toMatchObject({ text: '', pending: undefined, queued: [{ text: 'later', photos: [] }] })
    expect(box.get().notice?.text).toMatch(/nothing was done/)
  })

  it('leaves the copy of the page when the daemon ended meanwhile', async () => {
    const box = await asked()
    api.getChatResult.mockResolvedValue({ outcome: 'unconfirmed', returned: [], lost: true })
    await pass(2000)
    expect(box.get()).toMatchObject({ text: 'later', pending: undefined })
    expect(box.get().notice?.text).toMatch(/does not know whether the agent has read this/)
  })
})

describe('photos', () => {
  it('takes as many as a message can have, and says so', async () => {
    let n = 0
    api.uploadChatPhoto.mockImplementation(async () => `${++n}.png`)
    const box = new Outbox('s1')
    await box.addPhotos(Array.from({ length: MAX_PHOTOS + 1 }, picture))
    expect(box.get().photos).toHaveLength(MAX_PHOTOS)
    expect(box.get()).toMatchObject({ uploading: 0, notice: { text: 'A message can have 6 photos.' } })
    box.removePhoto('2.png')
    expect(box.get().photos).toEqual(['1.png', '3.png', '4.png', '5.png', '6.png'])
  })

  it('does not send while one is being added, and says when that fails', async () => {
    let fail = (_: Error) => {}
    api.uploadChatPhoto.mockReturnValue(new Promise((_, reject) => (fail = reject)))
    const box = written('hi')
    const adding = box.addPhotos([picture()])
    await box.send()
    expect(api.sendChatMessage).not.toHaveBeenCalled()
    fail(lost())
    await adding
    expect(box.get()).toMatchObject({ text: 'hi', uploading: 0, notice: { text: 'A photo was not added. The connection was lost.' } })
  })
})

describe('an earlier message written anew', () => {
  const earlier = { id: '20.0', kind: 'user' as const, text: 'first try', at: '2026-01-01T12:00:00Z' }
  const editing = (draft = '') => {
    const box = written(draft)
    box.startEdit('c~1', earlier)
    return box
  }

  it('sets the draft aside, also over a reload, and gives it back', () => {
    editing('my draft').write('second try')
    const box = new Outbox('s1')
    expect(box.get()).toMatchObject({ text: 'second try', editing: { conversation: 'c~1', entry: '20.0' } })
    box.startEdit('c~1', { ...earlier, id: '30.0', text: 'another' })
    expect(box.get().text).toBe('another')
    box.cancelEdit()
    expect(box.get()).toMatchObject({ text: 'my draft', editing: undefined })
  })

  it('is kept when its box is empty', () => {
    editing('my draft').write('')
    const box = new Outbox('s1')
    box.cancelEdit()
    expect(box.get().text).toBe('my draft')
  })

  it('goes once, in the place of the earlier one, and then the draft is back', async () => {
    api.editChatMessage.mockResolvedValue(sent('delivered', { went_back: true }))
    const box = editing('my draft')
    box.write('second try')
    void box.send()
    void box.send()
    expect(box.get().text).toBe('')
    await pass(0)
    expect(api.editChatMessage).toHaveBeenCalledOnce()
    expect(api.editChatMessage).toHaveBeenCalledWith('s1', { id: ID, text: 'second try', photos: [], conversation: 'c~1', entry: '20.0' })
    expect(api.sendChatMessage).not.toHaveBeenCalled()
    expect(box.get()).toMatchObject({ text: 'my draft', editing: undefined, outgoing: undefined })
    expect(api.forgetChatResult).toHaveBeenCalled()
  })

  it('stays an edit when nothing was changed', async () => {
    api.editChatMessage.mockResolvedValue(sent('refused', { reason: 'unfound' }))
    const box = editing('my draft')
    void box.send()
    await pass(0)
    expect(box.get()).toMatchObject({ text: 'first try', editing: { entry: '20.0' }, outgoing: undefined })
    expect(box.get().notice?.text).toMatch(/Nothing was changed/)
    box.cancelEdit()
    expect(box.get().text).toBe('my draft')
  })

  it.each([['/fork x', 'unsure'], ['/fast', 'default']] as const)('does not become %s, which needs a confirmation', async (text, reason) => {
    api.editChatMessage.mockResolvedValue(sent('refused', { reason }))
    const box = editing('my draft')
    box.write(text)
    void box.send()
    await pass(0)
    expect(box.get()).toMatchObject({ text, editing: { entry: '20.0' }, outgoing: undefined })
    expect(box.get().notice).toMatchObject({ text: expect.stringMatching(/nothing was changed. Cancel the edit/) })
    expect(box.get().notice?.confirm).toBeUndefined()
  })

  it('is a new message once the agent went back but did not get it', async () => {
    api.editChatMessage.mockResolvedValue(sent('refused', { reason: 'draft', went_back: true }))
    const box = editing('my draft')
    void box.send()
    await pass(0)
    expect(box.get()).toMatchObject({ text: 'first try\n\nmy draft', editing: undefined, outgoing: undefined })
    expect(box.get().notice?.text).toMatch(/went back.*not sent/)
  })

  it('keeps newer text and photos when a replacement fails after rewind', async () => {
    api.uploadChatPhoto.mockResolvedValueOnce('old.png').mockResolvedValueOnce('new.png')
    let respond: (reply: ChatSent) => void = () => {}
    api.editChatMessage.mockReturnValue(new Promise<ChatSent>((resolve) => { respond = resolve }))
    const box = editing('saved draft')
    box.write('  replacement  ')
    await box.addPhotos([picture()])
    void box.send()
    box.write('newer draft')
    await box.addPhotos([picture()])
    respond(sent('refused', { reason: 'not-submitted', went_back: true }))
    await pass(0)
    expect(box.get()).toMatchObject({
      text: '  replacement  \n\nnewer draft\n\nsaved draft',
      photos: ['old.png', 'new.png'], outgoing: undefined,
    })
  })

  it('keeps a leading bang literal and unchanged when retrying a failed replacement', async () => {
    api.editChatMessage.mockResolvedValue(sent('refused', { reason: 'not-submitted', went_back: true }))
    api.sendChatMessage.mockResolvedValue(sent('delivered'))
    const box = editing()
    box.write('!explain this')
    await box.send()
    expect(box.get().text).toBe('!explain this')
    await box.send()
    expect(api.sendChatMessage).toHaveBeenCalledWith('s1', { id: ID, photos: [], text: '!explain this' })
  })

  it('may have arrived when the agent went back and nobody knows more', async () => {
    api.editChatMessage.mockResolvedValue(sent('unconfirmed', { went_back: true }))
    const box = editing('my draft')
    void box.send()
    await pass(0)
    expect(box.get()).toMatchObject({ text: 'my draft', outgoing: { state: 'unsure', text: 'first try' } })
    expect(box.get().outgoing?.edit).toBeUndefined()
  })

  it('looks for the result when the connection was lost, and never sends twice', async () => {
    api.editChatMessage.mockRejectedValue(lost())
    api.getChatResult.mockRejectedValueOnce(lost()).mockResolvedValue(sent('delivered', { went_back: true }))
    const box = editing('my draft')
    void box.send()
    await pass(5000)
    expect(box.get()).toMatchObject({ text: 'my draft', outgoing: undefined })
    expect(api.editChatMessage).toHaveBeenCalledOnce()
  })

  it('goes on looking after a reload', async () => {
    api.editChatMessage.mockReturnValue(new Promise(() => {}))
    void editing('my draft').send()
    api.getChatResult.mockResolvedValue(sent('refused', { reason: 'unfound' }))
    const box = new Outbox('s1')
    await pass(0)
    expect(box.get()).toMatchObject({ text: 'first try', editing: { entry: '20.0' } })
  })

  it('is still an edit when the request never came', async () => {
    api.editChatMessage.mockRejectedValue(lost())
    api.getChatResult.mockRejectedValue(unknown())
    const box = editing('my draft')
    void box.send()
    await pass(5000)
    expect(box.get()).toMatchObject({ text: 'first try', editing: { entry: '20.0' }, outgoing: undefined })
  })

  it('says so when nobody knows whether the agent went back', async () => {
    api.editChatMessage.mockRejectedValue(lost())
    api.getChatResult.mockResolvedValue(sent('unconfirmed'))
    const box = editing()
    void box.send()
    await pass(0)
    expect(box.get()).toMatchObject({ text: 'first try', editing: undefined, outgoing: undefined })
    expect(box.get().notice?.text).toMatch(/not known whether the agent went back/)
  })
})
