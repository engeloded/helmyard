import { describe, expect, it } from 'vitest'
import { addEntry, commentsOf, moveEntry, readConfig, removeEntry, setValue, valueAt, type Value } from '../lib/config/configText'

// The form changes the text of the file, which is the user's: what it does not touch stays as it
// was, byte for byte, and no comment is lost.

const FILE = `# My settings

agents:
  # the one for work
  work:                       # through the router
    harness: claude
    command: [router, claude]   # never a shell
    models: [opus, sonnet]
  spare:
    harness: codex
default_agent: work           # for now

tasks: { mode: jira, site: https://x.example }   # read-only
actions:                      # order matters
  build:
    label: Build
    prompt: "/build {key}"

  # last resort
  chat: { prompt: 'Read {key}.' }
hook_folders:
  - ~/code        # all of it
  # and
  - /srv/work
permissions: ask
`

const set = (text: string, path: string, value: Value | undefined) => setValue(text, path.split('/'), value)
const get = (text: string, path: string) => valueAt(readConfig(text), path.split('/'))

describe('readConfig', () => {
  it('gives the values in the order of the file, as the words that were written', () => {
    const root = readConfig(FILE)!
    expect([...(root.get('agents') as Map<string, Value>).keys()]).toEqual(['work', 'spare'])
    expect(get(FILE, 'agents/work/models')).toEqual(['opus', 'sonnet'])
    expect(get('alerts: {phone: true}\ntasks: {mode: off}\nprojects: {1: {folder: 007}}\n', 'alerts/phone')).toBe(true)
    expect(get('tasks: {mode: off}\n', 'tasks/mode')).toBe('off')
    expect(get('projects: {1: {folder: 007}}\n', 'projects/1/folder')).toBe('007')
  })

  it.each([['nothing', '', 0], ['comments', '# a\n', 0]])('takes %s for no settings', (_name, text, size) => {
    expect(readConfig(text)?.size).toBe(size)
  })

  it.each(['a: [', 'a: 1\na: 2\n', '- a\n', 'a: &x 1\nb: *x\n', 'a: 1\n---\nb: 1\n'])('gives null for what the form cannot show: %j', (text) => {
    expect(readConfig(text)).toBeNull()
  })
})

describe('setValue', () => {
  it.each<[string, string, Value | undefined, string, string]>([
    ['a word', 'permissions', 'yolo', 'permissions: ask', 'permissions: yolo'],
    ['a word before a comment', 'default_agent', 'spare', 'default_agent: work ', 'default_agent: spare '],
    ['one that has to be quoted', 'actions/build/label', 'Build: it #1', 'label: Build', 'label: "Build: it #1"'],
    ['a list on a line', 'agents/work/command', ['router', '--x', 'claude'], '[router, claude]', '[router, --x, claude]'],
    ['a key in braces', 'tasks/mode', 'off', 'mode: jira', 'mode: off'],
    ['a new key in braces', 'tasks/email', 'me@x.example', 'x.example }', 'x.example, email: me@x.example }'],
    ['a new key in a block', 'agents/spare/models', ['a', 'b'], 'harness: codex\n', 'harness: codex\n    models: [a, b]\n'],
    ['an item of a block list', 'hook_folders', ['~/code', '/srv/other'], '- /srv/work', '- /srv/other'],
    ['another item', 'hook_folders', ['~/code', '/srv/work', '/new'], '- /srv/work\n', '- /srv/work\n  - /new\n'],
    ['fewer items', 'hook_folders', ['~/code'], '  - /srv/work\n', ''],
    ['no longer a key in braces', 'tasks/site', undefined, ', site: https://x.example', ''],
    ['a key above a comment', 'agents/work/base_url', 'https://y.example', 'models: [opus, sonnet]\n', 'models: [opus, sonnet]\n    base_url: https://y.example\n'],
    ['a prompt for each', 'actions/build/prompt', new Map([['claude', '/a'], ['codex', '$a']]), '"/build {key}"', '{ claude: /a, codex: "$a" }'],
  ])('changes only %s', (_name, path, value, before, after) => {
    const next = set(FILE, path, value)
    expect(next).toBe(FILE.replace(before, after))
    expect(get(next, path)).toEqual(value)
  })

  it('keeps the comment of a key that goes', () => {
    const next = set(FILE, 'default_agent', undefined)
    expect(next).toBe(FILE.replace('default_agent: work           # for now', '# for now'))
  })

  it('takes a group away with its last key, but no agent, project or action', () => {
    expect(set('a: 1\nalerts:\n  phone: true\n', 'alerts/phone', undefined)).toBe('a: 1\n')
    expect(set('actions:\n  x:\n    label: X\n', 'actions/x/label', undefined)).toBe('actions:\n  x: {}\n')
  })

  it('makes what is above a new key', () => {
    expect(set('', 'recovery/default', 'ask')).toBe('recovery:\n  default: ask\n')
    expect(set('# mine', 'theme/palette', 'iris')).toBe('# mine\ntheme:\n  palette: iris\n')
    expect(get(set('alerts:\n', 'alerts/phone', true), 'alerts/phone')).toBe(true)
  })

  it('writes a text of several lines as a block, and changes it again', () => {
    const lines = 'Read {key}.\n\n  Then: wait #1'
    const one = set(FILE, 'actions/build/prompt', lines)
    expect(one).toContain('    prompt: |-\n      Read {key}.\n\n        Then: wait #1\n')
    expect(get(one, 'actions/build/prompt')).toBe(lines)
    const two = set(one, 'actions/build/prompt', 'Short')
    expect(two).toBe(FILE.replace('"/build {key}"', 'Short'))
  })

  it.each(['true', 'null', '12', '0x1', '1_000', '2026-01-01', '~', '- a', ' a ', 'a #b', 'a: b', '@x', '*a', '{key}', 'a\\"b', 'é\t\u0085', '', 'x:', '1e3', '.5', '<<'])(
    'keeps %j a text',
    (word) => {
      expect(get(set(FILE, 'actions/build/label', word), 'actions/build/label')).toBe(word)
      expect(get(set(FILE, 'agents/work/command', [word, 'x']), 'agents/work/command')).toEqual([word, 'x'])
    },
  )

  it('keeps the comments inside a list over several lines', () => {
    const text = 'shell: [\n  zsh, # mine\n  -l, # login\n]\n'
    const next = set(text, 'shell', ['bash', '-l'])
    expect(get(next, 'shell')).toEqual(['bash', '-l'])
    expect(commentsOf(next)).toEqual(['# mine', '# login'])
  })
})

describe('the named entries', () => {
  it('adds one at the end of its group', () => {
    const next = addEntry(FILE, 'agents', 'third', new Map([['harness', 'codex']]))
    expect(next).toBe(FILE.replace('    harness: codex\n', '    harness: codex\n  third:\n    harness: codex\n'))
    expect(addEntry('', 'agents', 'a', new Map([['harness', 'claude']]))).toBe('agents:\n  a:\n    harness: claude\n')
  })

  it('moves one with the comment above it', () => {
    const next = moveEntry(FILE, 'actions', 'chat', -1)
    expect([...(get(next, 'actions') as Map<string, Value>).keys()]).toEqual(['chat', 'build'])
    expect(next).toContain('actions:                      # order matters\n  # last resort\n  chat: { prompt: \'Read {key}.\' }\n\n  build:\n')
    expect(moveEntry(next, 'actions', 'chat', 1)).toBe(FILE)
    expect(moveEntry(FILE, 'actions', 'chat', 1)).toBe(FILE)
  })

  it('moves one in braces', () => {
    expect(moveEntry('actions: { a: {}, b: {} }\n', 'actions', 'b', -1)).toBe('actions: { b: {}, a: {} }\n')
  })

  it('removes one, and the group with the last', () => {
    expect(removeEntry(FILE, 'agents', 'spare')).toBe(FILE.replace('  spare:\n    harness: codex\n', ''))
    expect(removeEntry('actions:\n  a: {}\n# end\n', 'actions', 'a')).toBe('# end\n')
  })

  it('keeps the comments of a group that are outside its last entry', () => {
    const text = 'a: 1\nactions:   # order matters\n  # about all\n  x:   # own\n    label: X # own too\n  # after\nb: 2\n'
    const next = removeEntry(text, 'actions', 'x')
    expect(commentsOf(next)).toEqual(['# order matters', '# about all', '# after'])
    expect(readConfig(next)).toEqual(readConfig('a: 1\nb: 2\n'))
    expect(removeEntry('actions: { x: {} } # why\n', 'actions', 'x')).toBe('# why\n')
  })
})

describe('a list of folders of a project', () => {
  const file = '# mine\nprojects:\n  shop:\n    folder: ~/work/shop   # main\n'
  const set = (text: string, folders?: string[]) => setValue(text, ['projects', 'shop', 'folders'], folders)

  it('is added, shortened and taken away again without a trace', () => {
    const one = set(file, ['~/work/api'])
    expect(one).toBe(`${file}    folders: [~/work/api]\n`)
    expect(set(set(one, ['~/work/api', '~/b', '~/c']), ['~/work/api', '~/c'])).toBe(`${file}    folders: [~/work/api, ~/c]\n`)
    expect(set(one)).toBe(file)
  })

  it('keeps the comments of a list of lines', () => {
    const block = `${file}    folders:   # more\n      - /a   # first\n      - /b\n      - /c\n`
    expect(set(block, ['/a', '/c'])).toBe(`${file}    folders:   # more\n      - /a   # first\n      - /c\n`)
    const none = set(block)
    expect(commentsOf(none)).toEqual(commentsOf(block))
    expect(valueAt(readConfig(none), ['projects', 'shop', 'folders'])).toBeUndefined()
  })
})
