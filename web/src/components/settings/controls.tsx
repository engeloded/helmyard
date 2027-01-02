import { useState, useId } from 'react'
import { ArrowDown, ArrowUp, Plus, X } from 'lucide-react'
import type { ConfigField } from '@/api/types'
import { FolderField } from '@/components/FolderField'
import { FolderList } from '@/components/FolderList'
import { Button } from '@/components/ui/button'
import { Segmented } from '@/components/ui/segmented'
import { Switch } from '@/components/ui/switch'
import { useFolderChoices } from '@/hooks/useFolderChoices'
import type { Value } from '@/lib/config/configText'
import { same } from '@/lib/config/configText'
import { labelOf } from '@/lib/config/formPlan'
import { wordOf } from '@/lib/config/words'
import { joinCommand, splitCommand } from '@/lib/commandLine'
import { useTheme, type Theme } from '@/components/ui/theme-provider'
import { cn } from '@/lib/utils'
import { inputClass } from './inputClass'
import { ListenControl } from './ListenFields'
import { PaletteThumbs } from './PaletteThumbs'
import { Tip } from '@/components/ui/tip'

/** One control of the form. undefined takes the key out of the file, so that the default holds. */
export interface ControlProps {
  id: string
  describedBy: string
  field: ConfigField
  value: Value | undefined
  /** What the key can be, where the file itself says so. */
  choices?: string[]
  /** A choice that is shown and cannot be made now. */
  blocked?: string
  /** Whether the saved file has the key. Then its default is written too, and the line stays with its comment. */
  isSaved?: boolean
  /** Whether the daemon refuses what stands there. */
  isWrong?: boolean
  /** The project that the key is of. */
  entry?: string
  /** Folders that a list of folders has besides its own. */
  besides?: string[]
  onSet: (value: Value | undefined, below?: string) => void
}

/** What to write for a value that may be the default. */
const written = (next: string | boolean, { field, isSaved }: ControlProps) => (next === field.default && !isSaved ? undefined : next)

const plainInput = { spellCheck: false, autoCapitalize: 'none', autoCorrect: 'off', autoComplete: 'off' } as const

const textOf = (value: Value | undefined) => (typeof value === 'string' ? value : typeof value === 'boolean' ? String(value) : '')
const listOf = (value: Value | undefined): string[] =>
  Array.isArray(value) ? value.map((item) => textOf(item)) : typeof value === 'string' ? [value] : []

/** Whether it stays as it is on a line of its own, which `linesOf` trims. */
const isLine = (item: Value) => typeof item === 'string' && item !== '' && item === item.trim() && !item.includes('\n')
/** A command shows its words quoted, so any word but one of more lines can be shown. */
const isWord = (item: Value) => typeof item === 'string' && !item.includes('\n')

/** Whether a control can show what stands there. */
export function canShow(field: ConfigField, value: Value | undefined): boolean {
  if (value === undefined || value === null) return true
  switch (field.type) {
    case 'list':
    case 'folders':
      return (Array.isArray(value) ? value : [value]).every(isLine)
    case 'command':
      return (Array.isArray(value) ? value : [value]).every(isWord)
    case 'number':
      return typeof value === 'number' || (typeof value === 'string' && /^\d+$/.test(value))
    case 'prompt':
    case 'secret':
      return typeof value === 'string' ? field.type === 'prompt' : value instanceof Map && (field.type === 'prompt' || canShow({ ...field, type: 'command' }, value.get('command')))
    default:
      return typeof value === 'string' || typeof value === 'boolean'
  }
}

function NumberControl({ id, describedBy, field, value, onSet }: ControlProps) {
  return (
    <input
      id={id}
      aria-describedby={describedBy}
      type="number"
      inputMode="numeric"
      min={0}
      step={1}
      className={cn(inputClass, 'max-w-32')}
      value={value === undefined || value === null ? '' : String(value)}
      placeholder={typeof field.default === 'number' ? String(field.default) : 'not set'}
      // What is no whole number stays as typed, so that the daemon can say why it is refused.
      onChange={(e) => onSet(e.target.value === '' ? undefined : /^\d+$/.test(e.target.value) ? Number(e.target.value) : e.target.value)}
    />
  )
}

function TextControl(props: ControlProps) {
  const { id, describedBy, field, value, onSet } = props
  if (field.type === 'folder') return <FolderControl {...props} />
  return (
    <input
      id={id}
      aria-describedby={describedBy}
      className={cn(inputClass, field.type !== 'text' && 'font-mono md:text-[13px]')}
      value={textOf(value)}
      placeholder={(typeof field.default === 'string' || typeof field.default === 'number') && field.default ? String(field.default) : 'not set'}
      inputMode={field.type === 'number' ? 'numeric' : undefined}
      onChange={(e) => onSet(e.target.value || undefined)}
      {...plainInput}
    />
  )
}

function FolderControl({ id, describedBy, field, value, onSet }: ControlProps) {
  const choices = useFolderChoices()
  return (
    <FolderField
      id={id}
      aria-describedby={describedBy}
      className={cn(inputClass, 'font-mono md:text-[13px]')}
      value={textOf(value)}
      choices={choices}
      placeholder={typeof field.default === 'string' && field.default ? field.default : 'not set'}
      onPick={(folder) => onSet(folder || undefined)}
    />
  )
}

function FoldersControl({ id, describedBy, field, value, entry, besides, onSet }: ControlProps) {
  const choices = useFolderChoices()
  return (
    <FolderList
      id={id}
      describedBy={describedBy}
      labelledBy={`${id}-label`}
      folders={listOf(value)}
      besides={besides}
      choices={choices}
      project={entry}
      // The main folder of a project is its first.
      rowLabel={(at) => (entry ? `Folder ${at + 2} of ${entry}` : `${labelOf(field.path)} ${at + 1}`)}
      onChange={(next) => onSet(next.length > 0 ? next : undefined)}
    />
  )
}

/** The most choices that stand beside each other. */
const IN_A_ROW = 3

function FlagControl(props: ControlProps) {
  const { id, describedBy, field, value, onSet } = props
  return (
    <div className="flex justify-end">
      <Switch id={id} aria-describedby={describedBy} checked={(value ?? field.default) === true} onChange={(next) => onSet(written(next, props))} />
    </div>
  )
}

function ChoiceControl(props: ControlProps) {
  const { id, describedBy, field, value, choices, blocked, onSet } = props
  const now = textOf(value)
  const options = choices ?? field.choices ?? []
  const byDefault = typeof field.default === 'string' ? field.default : ''
  const required = field.path.endsWith('.harness') && now !== ''
  if (!choices && options.length <= IN_A_ROW && (byDefault || required)) {
    return (
      <Segmented
        id={id}
        aria-labelledby={`${id}-label`}
        aria-describedby={describedBy}
        options={options.map((choice) => ({ value: choice, label: wordOf(choice, field.path), disabled: choice === blocked }))}
        value={now || byDefault}
        onChange={(next) => onSet(written(next, props))}
      />
    )
  }
  // The names that the user gave stay as they are.
  const say = choices ? (name: string) => name : (name: string) => wordOf(name, field.path)
  const select = (
    <select id={id} aria-describedby={describedBy} className={inputClass} value={now} onChange={(e) => onSet(e.target.value || undefined)}>
      {/* The choice that follows the seasons stands first, before the default. */}
      {field.path === 'theme.palette' && options.includes('seasons') && <option value="seasons">{say('seasons')}</option>}
      {!required && <option value="">{byDefault ? `${say(byDefault)} (default)` : field.path === 'default_agent' ? 'The first one' : 'Default'}</option>}
      {!options.includes(now) && now !== '' && <option value={now}>{now}</option>}
      {options
        .filter((choice) => (choice !== byDefault || choice === now) && !(field.path === 'theme.palette' && choice === 'seasons'))
        .map((choice) => (
          <option key={choice} value={choice} disabled={choice === blocked}>
            {say(choice)}
          </option>
        ))}
    </select>
  )
  if (field.path !== 'theme.palette') return select
  return (
    <div>
      {select}
      <PaletteThumbs choices={options} chosen={now || byDefault} onPick={(choice) => onSet(written(choice, props))} />
      <ModeChoice />
    </div>
  )
}

/** Day or night, which is kept in this browser and not in the configuration, and counts at once. */
function ModeChoice() {
  const { theme, setTheme } = useTheme()
  const id = useId()
  return (
    <div className="mt-3">
      <label htmlFor={id} className="mb-1 block font-medium">Day and night</label>
      <select id={id} className={inputClass} value={theme} onChange={(event) => setTheme(event.target.value as Theme)}>
        <option value="light">Day</option>
        <option value="dark">Night</option>
        <option value="auto">Auto, by the time</option>
        <option value="system">As the system</option>
      </select>
      <p className="mt-1 text-xs text-muted-foreground">For this browser. Auto is day from 7:00 to 19:00.</p>
    </div>
  )
}

const linesOf = (text: string) => text.split('\n').map((line) => line.trim()).filter(Boolean)

/** A list with one item on each line. What is typed stays as it is while it says the same. */
function LinesControl({ id, describedBy, value, placeholder, onSet }: Omit<ControlProps, 'field'> & { placeholder: string }) {
  const items = listOf(value)
  const [draft, setDraft] = useState<string | null>(null)
  const text = draft !== null && same(linesOf(draft), items) ? draft : items.join('\n')
  return (
    <textarea
      id={id}
      aria-describedby={describedBy}
      className={cn(inputClass, 'font-mono md:text-[13px]')}
      rows={Math.max(2, text.split('\n').length)}
      wrap="off"
      value={text}
      placeholder={placeholder}
      onChange={(e) => {
        setDraft(e.target.value)
        const next = linesOf(e.target.value)
        if (!same(next, items)) onSet(next.length > 0 ? next : undefined)
      }}
      {...plainInput}
    />
  )
}

/** A command as one line. The file has its words apart; one that it has as a line is read the same. */
function CommandControl({ id, describedBy, value, placeholder, onSet }: Omit<ControlProps, 'field'> & { placeholder: string }) {
  const line = typeof value === 'string' ? splitCommand(value) : null
  const words = line ? line.words : listOf(value)
  const [draft, setDraft] = useState<string | null>(null)
  const typed = draft === null ? null : splitCommand(draft)
  const text = typed && same(typed.words, words) ? draft! : line?.open ? String(value) : joinCommand(words)
  // One word with blanks in it is most likely a whole command line that was taken as a name.
  const [first] = words
  const isUnsplit = words.length === 1 && /\s/.test(first) && (!/^~?\//.test(first) || first.includes(' -'))
  const set = (next: string[]) => onSet(next.length > 0 ? next : undefined)
  return (
    <div className="space-y-1.5">
      <input
        id={id}
        aria-describedby={describedBy}
        className={cn(inputClass, 'font-mono md:text-[13px]')}
        value={text}
        placeholder={placeholder}
        onChange={(e) => {
          setDraft(e.target.value)
          const next = splitCommand(e.target.value)
          // With a quote that is not closed it stays one line, which the daemon refuses.
          if (next.open) onSet(e.target.value)
          else if (typeof value === 'string' || !same(next.words, words)) set(next.words)
        }}
        {...plainInput}
      />
      {(typed ?? line)?.open && <p className="text-xs text-warning-foreground">A quote is not closed.</p>}
      {isUnsplit && (
        <div className="space-y-1 text-xs text-warning-foreground">
          <p>This is read as the name of one program, with its blanks.</p>
          <Button variant="outline" size="sm" className="h-8 text-xs" onClick={() => set(splitCommand(first).words)}>
            Split into program and arguments
          </Button>
        </div>
      )}
    </div>
  )
}

/** A list out of a fixed set, whose order counts. */
function OrderControl({ describedBy, id, field, value, onSet }: ControlProps) {
  const items = value === undefined ? listOf(field.default as string[]) : listOf(value)
  const swap = (i: number) => onSet(items.map((item, at) => (at === i ? items[i - 1] : at === i - 1 ? items[i] : item)))
  const small = 'h-8 w-8 p-0'
  return (
    <div id={id} role="group" aria-describedby={describedBy} className="space-y-1.5">
      <ol className="space-y-1">
        {items.map((item, i) => (
          <li key={item} className="flex items-center gap-1 rounded-lg border border-input bg-background pl-3 text-sm">
            <span className="min-w-0 flex-1 truncate">{wordOf(item)}</span>
            <Tip label={`Move ${item} up`}>
              <Button variant="ghost" size="sm" className={small} aria-label={`Move ${item} up`} disabled={i === 0} onClick={() => swap(i)}>
                <ArrowUp aria-hidden="true" className="h-4 w-4" />
              </Button>
            </Tip>
            <Tip label={`Move ${item} down`}>
              <Button variant="ghost" size="sm" className={small} aria-label={`Move ${item} down`} disabled={i === items.length - 1} onClick={() => swap(i + 1)}>
                <ArrowDown aria-hidden="true" className="h-4 w-4" />
              </Button>
            </Tip>
            <Tip label={`Leave out ${item}`}>
              <Button variant="ghost" size="sm" className={small} aria-label={`Leave out ${item}`} onClick={() => onSet(items.filter((other) => other !== item))}>
                <X aria-hidden="true" className="h-4 w-4" />
              </Button>
            </Tip>
          </li>
        ))}
      </ol>
      <div className="flex flex-wrap gap-1">
        {(field.choices ?? [])
          .filter((choice) => !items.includes(choice))
          .map((choice) => (
            <Button key={choice} variant="outline" size="sm" className="h-8 gap-1 text-xs" onClick={() => onSet([...items, choice])}>
              <Plus aria-hidden="true" className="h-3.5 w-3.5" />
              {wordOf(choice)}
            </Button>
          ))}
        {value !== undefined && (
          <Button variant="ghost" size="sm" className="h-8 text-xs" onClick={() => onSet(undefined)}>
            Back to the default
          </Button>
        )}
      </div>
    </div>
  )
}

const KINDS = { env: 'In a variable', file: 'In a file', command: 'Printed by a command' } as const
type Kind = keyof typeof KINDS

function SecretControl({ id, describedBy, field, value, onSet }: ControlProps) {
  const inFile = value instanceof Map ? ([...value.keys()].find((key) => key in KINDS) as Kind | undefined) : undefined
  // Chosen, but nothing is typed yet, so that the file does not have it.
  const [chosen, setChosen] = useState<{ kind: Kind; over: Value | undefined } | null>(null)
  // It holds only over the value that it was chosen for: the file can come to say another.
  const holds = chosen !== null && same(chosen.over, value)
  if (chosen && !holds) setChosen(null)
  const kind = (holds ? chosen.kind : inFile) ?? ''
  const here = value instanceof Map && kind !== '' ? value.get(kind) : undefined
  const put = (next: Value | undefined) => {
    if (kind === '') return
    setChosen(next === undefined ? { kind, over: undefined } : null)
    onSet(next === undefined ? undefined : new Map([[kind, next]]))
  }
  const common = { id: `${id}-where`, describedBy, field, value: here, onSet: put }
  return (
    <div className="space-y-1.5">
      <select
        id={id}
        aria-describedby={describedBy}
        className={inputClass}
        value={kind}
        onChange={(e) => {
          const next = e.target.value as Kind | ''
          setChosen(next === '' ? null : { kind: next, over: value })
          if (next === '') onSet(undefined)
        }}
      >
        <option value="">Not set</option>
        {Object.entries(KINDS).map(([name, label]) => (
          <option key={name} value={name}>
            {label}
          </option>
        ))}
      </select>
      {kind !== '' && (
        <label className="block space-y-1 text-xs text-muted-foreground">
          {kind === 'env' ? 'The name of the variable, not the key itself' : kind === 'file' ? 'The path of the file' : 'The command, as on a command line'}
          {kind === 'command' ? (
            <CommandControl {...common} placeholder="pass show my-key" />
          ) : (
            <input
              id={common.id}
              className={cn(inputClass, 'font-mono md:text-[13px]')}
              value={textOf(here)}
              placeholder={kind === 'env' ? 'MY_API_KEY' : '~/.config/sessionbay/key'}
              onChange={(e) => put(e.target.value || undefined)}
              {...plainInput}
            />
          )}
        </label>
      )}
    </div>
  )
}

function PromptControl({ id, describedBy, value, onSet }: ControlProps) {
  const each = value instanceof Map
  const area = (key: string, label: string | null, text: Value | undefined, put: (next: string | undefined) => void) => (
    <label key={key} className="block space-y-1 text-xs text-muted-foreground">
      {label}
      <textarea
        id={label ? `${id}-${key}` : id}
        aria-describedby={describedBy}
        className={inputClass}
        rows={Math.max(2, textOf(text).split('\n').length)}
        value={textOf(text)}
        placeholder="{key}"
        onChange={(e) => put(e.target.value || undefined)}
      />
    </label>
  )
  return (
    <div className="space-y-1.5">
      {each
        ? [area('claude', 'For Claude Code', value.get('claude'), (v) => onSet(v, 'claude')), area('codex', 'For Codex', value.get('codex'), (v) => onSet(v, 'codex'))]
        : area('all', null, value, onSet)}
      <div className="flex items-center justify-between gap-3 text-xs text-muted-foreground">
        One each for Claude Code and Codex
        <Switch
          aria-label="One prompt each for Claude Code and Codex"
          checked={each}
          onChange={(on) => {
            const text = each ? textOf(value.get('claude') ?? value.get('codex')) : textOf(value) || '{key}'
            onSet(on ? new Map([['claude', text], ['codex', text]]) : text || undefined)
          }}
        />
      </div>
    </div>
  )
}

/** One line that the agent is told, which the box starts with. */
function GoOnControl({ id, describedBy, field, value, onSet }: ControlProps) {
  const byDefault = String(field.default ?? '')
  const text = value === undefined ? byDefault : textOf(value)
  return (
    <div className="space-y-1.5">
      <textarea
        id={id}
        aria-describedby={describedBy}
        className={inputClass}
        rows={4}
        maxLength={2000}
        value={text}
        placeholder={byDefault}
        // The daemon takes one line without control characters.
        onChange={(e) => onSet(e.target.value.replace(/[\r\n\t]+/g, ' ').replace(/\p{Cc}/gu, ''))}
      />
      <Button variant="outline" size="sm" className="h-8 text-xs" disabled={text === byDefault} onClick={() => onSet(undefined)}>
        Reset to default
      </Button>
    </div>
  )
}

export function Control(props: ControlProps) {
  const { field, choices } = props
  if (field.type === 'secret') return <SecretControl {...props} />
  if (field.type === 'prompt') return <PromptControl {...props} />
  if (field.path === 'recovery.prompt') return <GoOnControl {...props} />
  if (field.path === 'listen') return <ListenControl value={textOf(props.value) || String(field.default ?? '')} isWrong={props.isWrong ?? false} onSet={(next) => props.onSet(next === undefined ? next : written(next, props))} />
  if (field.type === 'flag') return <FlagControl {...props} />
  if (field.type === 'number') return <NumberControl {...props} />
  if (field.type === 'choice' || choices) return <ChoiceControl {...props} />
  if (field.type === 'list' && field.choices) return <OrderControl {...props} />
  if (field.type === 'command') return <CommandControl {...props} placeholder={field.default ? joinCommand(field.default as string[]) : 'program --argument'} />
  if (field.type === 'folders') return <FoldersControl {...props} />
  if (field.type === 'list') return <LinesControl {...props} placeholder="One on each line" />
  return <TextControl {...props} />
}
