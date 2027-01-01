// The settings file of a board, which is JSON. The fields and the text change the same file, and the
// daemon alone says what is right. Nothing here is changed in place.

export type Json = string | number | boolean | null | Json[] | { [key: string]: Json }
export type JsonObject = { [key: string]: Json }

export const isObject = (value: Json | undefined): value is JsonObject => typeof value === 'object' && value !== null && !Array.isArray(value)

/** The file's settings, or null while the text is no JSON object. */
export function readSettings(text: string): JsonObject | null {
  try {
    const found = JSON.parse(text) as Json
    return isObject(found) ? found : null
  } catch {
    return null
  }
}

export const writeSettings = (settings: JsonObject) => `${JSON.stringify(settings, null, 2)}\n`

/** The value at a path such as `files.folder`. */
export function settingAt(settings: JsonObject, path: string): Json | undefined {
  return path.split('.').reduce<Json | undefined>((inside, key) => (isObject(inside) ? inside[key] : undefined), settings)
}

/** The settings with another value there. undefined takes the key out, and a group that is then empty. */
export function withSetting(settings: JsonObject, path: string, value: Json | undefined): JsonObject {
  const [key, ...below] = path.split('.')
  const inside = settings[key]
  const next = below.length === 0 ? value : withSetting(isObject(inside) ? inside : {}, below.join('.'), value)
  const isGone = next === undefined || (below.length > 0 && value === undefined && isObject(next) && Object.keys(next).length === 0)
  if (isGone) return Object.fromEntries(Object.entries(settings).filter(([name]) => name !== key))
  return { ...settings, [key]: next }
}

export interface SettingField {
  path: string
  label: string
  about: string
  /** `lines` is a list with one on each line, and `json` a part that is edited as text. */
  kind: 'text' | 'number' | 'choice' | 'lines' | 'json' | 'axes'
  /** What holds without the key, as it is shown. */
  fallback?: string
  choices?: { value: string; label: string }[]
  /** Only for a board that is kept this way. */
  only?: 'files' | 'sqlite'
}

export interface SettingCard {
  title: string
  about?: string
  only?: 'files' | 'sqlite'
  fields: SettingField[]
}

export const CARDS: SettingCard[] = [
  {
    title: 'Project',
    fields: [
      { path: 'root', label: 'Folder', about: 'The project that the tickets are about.', kind: 'text' },
      { path: 'ids.prefix', label: 'Prefix', about: 'What the ids begin with, in capital letters and digits.', kind: 'text', fallback: 'TASK' },
      { path: 'ids.width', label: 'Digits', about: 'How many digits an id has at least. 3 gives 007.', kind: 'number', fallback: '3' },
    ],
  },
  {
    title: 'Where the tickets are kept',
    fields: [
      { path: 'backend', label: 'Kept in', about: 'A database on this machine, or files in the project’s repository.', kind: 'choice', fallback: 'files', choices: [{ value: 'files', label: 'Files' }, { value: 'sqlite', label: 'Database' }] },
      { path: 'sqlite.path', label: 'Database file', about: 'Where the database is.', kind: 'text', only: 'sqlite' },
      { path: 'backup.keep', label: 'Daily backups', about: 'How many are kept. 0 makes none.', kind: 'number', fallback: '7', only: 'sqlite' },
      { path: 'files.folder', label: 'Folder of the tickets', about: 'Inside the project.', kind: 'text', fallback: 'tasks', only: 'files' },
      { path: 'files.branch', label: 'Only on branch', about: 'Tickets are written on this branch alone. Empty for any.', kind: 'text', only: 'files' },
      { path: 'files.clean', label: 'Wait for a clean', about: 'What may have no uncommitted changes before a ticket is written.', kind: 'choice', fallback: 'folder', choices: [{ value: 'folder', label: 'Ticket folder' }, { value: 'repository', label: 'Repository' }], only: 'files' },
      { path: 'files.commit_prefix', label: 'Commit messages begin with', about: 'One line.', kind: 'text', fallback: 'tasks', only: 'files' },
      { path: 'files.index_title', label: 'Title of the index', about: 'The heading of INDEX.md.', kind: 'text', fallback: 'Task index', only: 'files' },
      { path: 'files.max_ticket_bytes', label: 'Largest ticket', about: 'In bytes, at least 1024. Empty for no limit.', kind: 'number', only: 'files' },
    ],
  },
  {
    title: 'Labels',
    about: 'A label is written axis:value, such as area:web. Each axis becomes a filter.',
    fields: [
      { path: 'labels.axes', label: 'Axes', about: 'Labels of an axis that is not here stay free.', kind: 'axes' },
      { path: 'labels.contract', label: 'File with values', about: 'A JSON file in the project that lists label values. An axis names one of its lists.', kind: 'text' },
    ],
  },
  {
    title: 'Components',
    about: 'How different spellings of a component become one. Without any of these, a component stays as it is written.',
    fields: [
      { path: 'components.aliases', label: 'Other spellings', about: 'JSON, by the spelling: {"Web site": "Web"}.', kind: 'json' },
      { path: 'components.acronyms', label: 'Acronyms', about: 'Words that are written in capitals, one on each line.', kind: 'lines' },
      { path: 'components.container.word', label: 'Word to leave out', about: 'One that is no component itself, such as app in “app checkout”.', kind: 'text' },
      { path: 'components.container.alone', label: 'If it stands alone', about: 'The component that is then meant. Needed with the word above.', kind: 'text' },
    ],
  },
  {
    title: 'Tests',
    about: 'Labels that name tests, for a project whose tests can be looked up by a command.',
    fields: [
      { path: 'test_labels.axis', label: 'Axis of the tests', about: 'Such as test, for labels like test:checkout.', kind: 'text' },
      { path: 'test_labels.command', label: 'Command that knows them', about: 'It runs on this machine, as you, in the project’s folder. The program and each argument stand on a line of their own.', kind: 'lines' },
    ],
  },
  {
    title: 'Release report',
    about: 'Whether everything for a release is done. It needs a required axis and a file with label values.',
    fields: [{ path: 'release', label: 'Report', about: 'JSON with axis, target, mapping, subject, group, role_axis and anchors. Empty for no report.', kind: 'json' }],
  },
]

/** How the board is kept, by its settings. */
export const keptIn = (settings: JsonObject) => (settings.backend === 'sqlite' ? 'sqlite' : 'files')

/** Whether what the daemon refuses is at this path, or inside it. */
export const isAt = (key: string | undefined, path: string) => key === path || Boolean(key && (key.startsWith(`${path}.`) || key.startsWith(`${path}[`)))

const shownFields = (settings: JsonObject) => CARDS.flatMap(({ fields }) => fields).filter(({ only }) => !only || only === keptIn(settings))

/** The field to go to for a key, if it has one. */
export const fieldOfKey = (settings: JsonObject | null, key: string) => (settings && key ? shownFields(settings).find(({ path }) => isAt(key, path))?.path : undefined)

/** The command that looks tests up, which runs on the machine. */
export function commandOf(settings: JsonObject | null): string[] {
  const command = settings && settingAt(settings, 'test_labels.command')
  return Array.isArray(command) ? command.map(String) : []
}
