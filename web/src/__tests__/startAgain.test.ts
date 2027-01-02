import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const script = readFileSync(resolve(__dirname, '../../public/start-again.js'), 'utf8')
const KEY = 'sessionbay-start-again:'

/** Runs the script as a page does, up to the page's load event. */
function load(started: boolean, storage: Pick<Storage, 'getItem' | 'setItem' | 'removeItem'> = sessionStorage, name = '') {
  const reload = vi.fn()
  let loaded = () => {}
  const dataset = started ? { started: '' } : {}
  new Function('addEventListener', 'document', 'sessionStorage', 'location', 'window', script)(
    (_: string, listener: () => void) => (loaded = listener),
    { documentElement: { dataset } },
    storage,
    { reload },
    { name },
  )
  expect(reload).not.toHaveBeenCalled()
  loaded()
  return reload
}

describe('start-again.js', () => {
  beforeEach(() => sessionStorage.clear())

  it('leaves a page alone whose app started', () => {
    expect(load(true)).not.toHaveBeenCalled()
  })

  it('loads a page again whose app did not start, and only once', () => {
    expect(load(false)).toHaveBeenCalledOnce()
    expect(load(false)).not.toHaveBeenCalled()
  })

  it('does it again after a start that went well', () => {
    load(false)
    load(true)
    expect(sessionStorage.getItem(KEY)).toBeNull()
    expect(load(false)).toHaveBeenCalledOnce()
  })

  it('does it for each pane, whatever the others did', () => {
    expect(load(false, sessionStorage, 'pane-1')).toHaveBeenCalledOnce()
    expect(load(false, sessionStorage, 'pane-2')).toHaveBeenCalledOnce()
    load(true, sessionStorage, 'pane-2')
    expect(load(false, sessionStorage, 'pane-1')).not.toHaveBeenCalled()
  })

  it('does nothing where the browser keeps no note of it', () => {
    const refuse = () => {
      throw new Error('no storage')
    }
    expect(load(false, { getItem: refuse, setItem: refuse, removeItem: refuse })).not.toHaveBeenCalled()
  })
})
