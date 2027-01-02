import { useId, useState, type ReactNode } from 'react'
import { ArrowDown, ArrowUp, ChevronRight, Plus, Trash2 } from 'lucide-react'
import type { ConfigField, ConfigProblem } from '@/api/types'
import { Button } from '@/components/ui/button'
import { addEntry, moveEntry, removeEntry, setValue, valueAt, type Group, type Named, type Path, type Value } from '@/lib/config/configText'
import { freshEntry, labelOf, wrongName, type Card, type Part } from '@/lib/config/formPlan'
import { counts, HOOKS, isKept, rootOf, type Where } from '@/lib/config/roots'
import { wordOf } from '@/lib/config/words'
import { bindLogin, changeLogin, loginKey, ticketsOf, type Logins } from '@/lib/config/ticketLogin'
import { leftLogin } from '@/lib/setupText'
import { randomTopic } from '@/lib/ntfy'
import { cn } from '@/lib/utils'
import { canShow, Control } from './controls'
import { inputClass } from './inputClass'
import { Tip } from '@/components/ui/tip'

interface FormContext {
  root: Group
  /** The file as it was read, without the changes. */
  saved: Group | null
  problems: ConfigProblem[]
  /** Makes a change of the text, and says so where it cannot be made. */
  edit: (change: (text: string) => string) => void
  openText: (line?: number) => void
  /** Whether an agent has the hooks. */
  hasHooks: boolean
  /** The programs that are on this machine: no other is offered. */
  installed: string[]
  /** Why an agent cannot be used now, by its name. */
  unavailable?: Record<string, string>
  /** A choice of a setting that cannot be made before something is installed: why, and the id of the card that does it. */
  notReady?: NotReady
  logins: Logins
}

export interface NotReady {
  field: string
  choice: string
  why: string
  card: string
}

/** Some keys can only be the name of an agent of the file. */
const NAMES_AN_AGENT = /^(?:default_agent|actions\.\*\.agent)$/

function agentsOf(root: Group, installed: string[]): string[] {
  const agents = root.get('agents')
  if (!(agents instanceof Map) || agents.size === 0) return installed
  return [...agents].filter(([, agent]) => !(agent instanceof Map) || installed.includes(String(agent.get('harness')))).map(([name]) => name)
}

const isUnder = (problem: ConfigProblem, path: string) => problem.path === path || Boolean(problem.path?.startsWith(path + '.'))

function Problems({ list }: { list: ConfigProblem[] }) {
  return list.map((p, i) => (
    <p key={i} className="text-xs text-destructive-text">
      {p.line ? `Line ${p.line}: ` : ''}
      {p.reason}
    </p>
  ))
}

/** A change of one key, with what a feature that is turned on cannot be without. */
function change(text: string, root: Group, saved: Group | null, path: Path, next: Value | undefined): string {
  // Left and never set are not the same for a source of tickets: what was left is no longer sent to Git.
  const isLeft = next === undefined && path[0] === 'projects' && path.slice(2).join('.') === 'tasks.mode' && valueAt(saved, path) !== undefined
  const made = setValue(text, path, isLeft ? 'off' : next)
  const needsTopic = path.join('.') === 'alerts.ntfy.enabled' && next === true && !valueAt(root, ['alerts', 'ntfy', 'topic'])
  return needsTopic ? setValue(made, ['alerts', 'ntfy', 'topic'], randomTopic()) : made
}

function FieldRow({ field, path, isIdle, root, saved, problems, edit, openText, installed, notReady, logins }: FormContext & { field: ConfigField; path: Path; isIdle?: boolean }) {
  const id = useId()
  const value = valueAt(root, path)
  const wrong = problems.filter((p) => isUnder(p, path.join('.')))
  // A switch stands beside its label also on a phone.
  // What the file has already can stay.
  const blocked = notReady?.field === field.path && valueAt(saved, path) !== notReady.choice ? notReady : undefined
  const isFlag = field.type === 'flag' && canShow(field, value)
  const login = loginKey(path)
  // Before the first key as well: the login can come from the file's own editor.
  const bind = login === 'site' ? () => bindLogin(root, String(path[1]), logins) : undefined
  const left = login === 'site' ? leftLogin(ticketsOf(root, String(path[1]), logins)) : ''
  return (
    <div
      id={path.join('.')}
      className={cn('grid scroll-mt-32 gap-x-6 gap-y-2 py-4 md:scroll-mt-20', isFlag ? 'grid-cols-[minmax(0,1fr)_auto] items-center' : 'lg:grid-cols-[minmax(0,5fr)_minmax(0,6fr)]')}
      data-field={path.join('.')}
    >
      <div className="space-y-0.5">
        <label id={`${id}-label`} htmlFor={id} className="text-sm font-medium">
          {labelOf(field.path)}
        </label>
        <p id={`${id}-about`} className="text-xs text-muted-foreground">
          {field.description}
          {blocked && ` ${wordOf(blocked.choice)} cannot be chosen yet: ${blocked.why}`}
          {field.type === 'command' && ' As on a command line: quotes keep blanks in one argument.'}
        </p>
      </div>
      <div className="min-w-0 space-y-1" onFocus={bind} onBlur={bind}>
        {canShow(field, value) ? (
          <Control
            id={id}
            describedBy={`${id}-about`}
            field={field}
            value={value}
            isWrong={wrong.length > 0}
            entry={path[0] === 'projects' ? path[1] : undefined}
            besides={field.path === 'projects.*.folders' ? [String(valueAt(root, ['projects', path[1], 'folder']) ?? '')] : undefined}
            blocked={blocked?.choice}
            isSaved={valueAt(saved, path) !== undefined}
            choices={NAMES_AN_AGENT.test(field.path) ? agentsOf(root, installed) : undefined}
            onSet={(next: Value | undefined, below?: string) => edit((text) => (login ? changeLogin(text, root, saved, logins, path, next) : change(text, root, saved, below ? [...path, below] : path, next)))}
          />
        ) : (
          <Button variant="outline" size="sm" id={id} onClick={() => openText()}>
            Change this one in the file
          </Button>
        )}
        {blocked && (
          <button type="button" className="min-tap-44 text-xs text-foreground underline underline-offset-2" onClick={() => document.getElementById(blocked.card)?.scrollIntoView?.({ block: 'start' })}>
            Go to the install of {wordOf(blocked.choice)}
          </button>
        )}
        {left && <p role="status" className="text-xs">{left}</p>}
        <Problems list={wrong} />
        {isIdle && <p className="text-xs text-muted-foreground">It is not in use as things are chosen, but it has to be right before anything can be saved.</p>}
      </div>
    </div>
  )
}

/** What tells an entry apart while it is closed. */
function brief(entry: Value): string {
  if (!(entry instanceof Map)) return ''
  const told = entry.get('command') ?? entry.get('folder') ?? entry.get('label') ?? entry.get('harness')
  const text = Array.isArray(told) ? told.join(' ') : String(told ?? '')
  const extra = entry.get('folders')
  const more = Array.isArray(extra) ? extra.length : extra ? 1 : 0
  return text && more > 0 && told === entry.get('folder') ? `${text} and ${more} more` : text
}

function Entry({ group, name, at, count, fields, ...context }: FormContext & { group: Named; name: string; at: number; count: number; fields: ConfigField[] }) {
  const { root, problems, edit, hasHooks, logins } = context
  const path = [group, name]
  const wrong = problems.some((p) => isUnder(p, path.join('.')))
  const [toggled, setToggled] = useState(false)
  const open = toggled || wrong
  const icon = 'h-9 w-9 p-0'
  // As in the form itself: one that does not count is not shown, unless it is wrong.
  const where: Where = { root, fields, hasHooks, entry: name }
  const pathIn = (field: ConfigField) => [...path, ...field.path.split('.').slice(2)]
  const isIdle = (field: ConfigField) => !counts(field.path, where)
  const isWrong = (field: ConfigField) => problems.some((p) => isUnder(p, pathIn(field).join('.')))
  return (
    <li id={path.join('.')} className="scroll-mt-32 md:scroll-mt-20 rounded-xl border border-border bg-background/40">
      <div className="flex items-center gap-0.5 pr-1">
        <button
          type="button"
          aria-expanded={open}
          onClick={() => setToggled(!open)}
          className="flex min-h-11 min-w-0 flex-1 items-center gap-2 rounded-xl px-3 text-left text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          <ChevronRight aria-hidden="true" className={cn('h-4 w-4 shrink-0 text-muted-foreground', open && 'rotate-90')} />
          <span className="shrink-0 font-medium">{name}</span>
          {!open && <span className="min-w-0 truncate font-mono text-xs text-muted-foreground">{brief(valueAt(root, path)!)}</span>}
        </button>
        {group !== 'projects' && count > 1 && (
          <>
            <Tip label={`Move ${name} up`}>
              <Button variant="ghost" size="sm" className={icon} aria-label={`Move ${name} up`} disabled={at === 0} onClick={() => edit((text) => moveEntry(text, group, name, -1))}>
                <ArrowUp aria-hidden="true" className="h-4 w-4" />
              </Button>
            </Tip>
            <Tip label={`Move ${name} down`}>
              <Button variant="ghost" size="sm" className={icon} aria-label={`Move ${name} down`} disabled={at === count - 1} onClick={() => edit((text) => moveEntry(text, group, name, 1))}>
                <ArrowDown aria-hidden="true" className="h-4 w-4" />
              </Button>
            </Tip>
          </>
        )}
        <Tip label={`Remove ${name}`}>
          <Button variant="ghost" size="sm" className={icon} aria-label={`Remove ${name}`} onClick={() => {
            if (group === 'projects') logins.delete(name)
            edit((text) => removeEntry(text, group, name))
          }}>
            <Trash2 aria-hidden="true" className="h-4 w-4" />
          </Button>
        </Tip>
      </div>
      {group === 'agents' && context.unavailable?.[name] && <p className="break-words px-3 pb-2 text-xs text-warning-foreground">{context.unavailable[name]}</p>}
      {open && (
        <div className="divide-y divide-border border-t border-border px-3">
          <Problems list={problems.filter((p) => p.path === path.join('.'))} />
          {fields
            .filter((field) => !isIdle(field) || isWrong(field))
            .map((field) => (
              <FieldRow key={field.path} field={field} path={pathIn(field)} isIdle={isIdle(field)} {...context} />
            ))}
          <Kept paths={fields.filter((field) => isIdle(field) && !isWrong(field) && isKept(field.path, where)).map((field) => field.path)} />
        </div>
      )}
    </li>
  )
}

const ONE: Record<Named, string> = { agents: 'agent', projects: 'project', actions: 'button' }

function Entries({ part, isAlone, ...context }: FormContext & { part: Extract<Part, { kind: 'entries' }>; isAlone: boolean }) {
  const { root, edit, problems } = context
  const { group, about, fields } = part
  const [name, setName] = useState('')
  const id = useId()
  const value = root.get(group)
  const names = value instanceof Map ? [...value.keys()] : []
  const wrong = name ? wrongName(group, name, names) : ''
  // Without any, there are two built-in agents, and the first one written would replace them.
  const builtIn = group === 'agents' && names.length === 0
  const add = () =>
    edit((text) => {
      const all = builtIn ? ['claude', 'codex', ...(['claude', 'codex'].includes(name) ? [] : [name])] : [name]
      return all.reduce((made, one) => addEntry(made, group, one, freshEntry(group, one)), text)
    })
  return (
    <div id={group} className="scroll-mt-32 space-y-2 py-4 md:scroll-mt-20">
      {/* Alone in its card, it has the card's own title. */}
      {!isAlone && <h4 className="text-sm font-medium">{labelOf(about.path)}</h4>}
      <p className="text-xs text-muted-foreground">{about.description}</p>
      <Problems list={problems.filter((p) => p.path === group)} />
      {names.length > 0 && (
        <ul className="space-y-2">
          {names.map((one, at) => (
            <Entry key={one} group={group} name={one} at={at} count={names.length} fields={fields} {...context} />
          ))}
        </ul>
      )}
      {builtIn && <p className="text-xs text-muted-foreground">With the first one that you add, claude and codex are written down too, so that they stay.</p>}
      <form
        className="flex gap-2"
        onSubmit={(event) => {
          event.preventDefault()
          if (!name || wrong) return
          add()
          setName('')
        }}
      >
        <input
          className={cn(inputClass, 'max-w-56')}
          value={name}
          onChange={(e) => setName(e.target.value.trim())}
          placeholder={group === 'projects' ? 'PROJ' : 'name'}
          aria-label={`Name of a new ${ONE[group]}`}
          aria-describedby={wrong ? id : undefined}
          autoCapitalize="none"
          autoComplete="off"
          spellCheck={false}
        />
        <Button type="submit" variant="outline" className="gap-1.5" disabled={!name || Boolean(wrong)}>
          <Plus aria-hidden="true" className="h-4 w-4" />
          Add {ONE[group]}
        </Button>
      </form>
      {wrong && (
        <p id={id} className="text-xs text-destructive-text">
          {wrong}
        </p>
      )}
    </div>
  )
}

const pathOf = (part: Part) => (part.kind === 'entries' ? part.group : part.field.path)

/** What the file keeps of settings that are not shown, so that none is lost from sight. */
function Kept({ paths }: { paths: string[] }) {
  if (paths.length === 0) return null
  return <p className="py-3 text-xs text-muted-foreground">Not in use now, but kept in the config file: {paths.map(labelOf).join(', ')}.</p>
}

type Given = Omit<FormContext, 'installed' | 'logins'> & {
  fields: ConfigField[]
  cards: Card[]
  extras?: Record<string, ReactNode>
}

/** SettingsForm shows the keys of one section that count as things are chosen, and changes the text
 *  of the file. One that does not count is shown all the same while it is wrong. */
export function SettingsForm({ fields, cards, extras, ...given }: Given) {
  const [logins] = useState<Logins>(() => new Map())
  const context = { ...given, logins, installed: fields.find((field) => field.path === 'agents.*.harness')?.choices ?? ['claude', 'codex'] }
  const { root, problems, hasHooks } = given
  const where: Where = { root, fields, hasHooks }
  const all = cards.flatMap(({ parts }) => parts).map(pathOf)
  const isWrong = (path: string) => problems.some((problem) => isUnder(problem, path))
  const kept = all.filter((path) => !counts(path, where) && !isWrong(path) && isKept(path, where))
  // It stands under the choice that decides, or in its own card where that is no key.
  const keptIn = (parts: Part[]) => kept.filter((path) => (rootOf(path) === HOOKS ? parts.some((part) => pathOf(part) === path) : parts.some((part) => pathOf(part) === rootOf(path))))
  return (
    <div className="space-y-6">
      {cards.map(({ title, parts }) => {
        const shown = parts.filter((part) => counts(pathOf(part), where) || isWrong(pathOf(part)))
        const hidden = keptIn(parts)
        if (shown.length === 0 && hidden.length === 0) return null
        return (
          <section key={title} aria-label={title}>
            <h3 className="mb-2 px-1.5 text-sm font-semibold">{title}</h3>
            <div className="glass divide-y divide-border rounded-[1.375rem] px-4">
              {shown.map((part) => {
                const isIdle = !counts(pathOf(part), where)
                return part.kind === 'entries' ? (
                  <Entries key={part.group} part={part} isAlone={parts.length === 1} {...context} />
                ) : (
                  <FieldRow key={part.field.path} field={part.field} path={part.field.path.split('.')} isIdle={isIdle} {...context} />
                )
              })}
              {extras?.[title]}
              <Kept paths={hidden} />
            </div>
          </section>
        )
      })}
    </div>
  )
}
