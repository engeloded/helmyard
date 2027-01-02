import { useId, useRef, useState, type ReactNode } from 'react'
import { Plus, X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Tip } from '@/components/ui/tip'
import type { Task, TaskBoard, TaskLook } from '@/api/tasks'
import { plural } from '@/lib/plural'
import { isClosed } from '@/lib/tasks/groups'
import { fieldLook, labelLook } from '@/lib/tasks/look'
import { partsIn } from '@/lib/tasks/plans'
import { PlanDialog } from './PlanDialog'
import { TicketPicker } from './TicketPicker'

/** What the user wants to do with how tickets hang together. */
export type PlanWish =
  | { kind: 'merge'; tasks: Task[]; /** Others can still be added. */ isOpen?: boolean }
  | { kind: 'split'; task: Task; text: string }
  | { kind: 'move'; tasks: Task[]; to?: Task }
  | { kind: 'fill'; epic: Task }

interface Common {
  board: TaskBoard
  /** The tickets of the list. */
  all: Task[]
  onChanged: () => Promise<unknown>
  onDone: (words: string) => void
  onClose: () => void
}

function Radios<V extends string>({ legend, options, value, onChange }: { legend: string; options: { value: V; label: ReactNode; about?: string }[]; value: V | undefined; onChange: (value: V) => void }) {
  const name = useId()
  return (
    <fieldset className="min-w-0">
      <legend className={labelLook}>{legend}</legend>
      <div className="max-h-56 overflow-y-auto">
        {options.map((option) => (
          <label key={option.value} className="min-tap-44 flex min-w-0 items-center gap-2.5 rounded-lg px-2 py-1.5 text-sm hover:bg-accent/60">
            <input type="radio" name={name} className="h-4 w-4 shrink-0 accent-primary" checked={value === option.value} onChange={() => onChange(option.value)} />
            <span className="min-w-0 break-words">
              {option.label}
              {option.about && <span className="block text-xs text-muted-foreground">{option.about}</span>}
            </span>
          </label>
        ))}
      </div>
    </fieldset>
  )
}

const Name = ({ of }: { of: Task }) => (
  <>
    <span className="font-mono text-xs">{of.key}</span> {of.title}
  </>
)

const ticketsIn = (look: TaskLook) => look.created.map(({ key }) => key).join(', ')

function MergeDialog({ tasks, isOpen, all, board, onDone, ...rest }: Common & { tasks: Task[]; isOpen?: boolean }) {
  const [first] = tasks
  const [picked, setPicked] = useState<string[]>([])
  const [into, setInto] = useState(first.key)
  const chosen = isOpen ? [first, ...all.filter((task) => picked.includes(task.key))] : tasks
  const stays = chosen.some((task) => task.key === into) ? into : first.key
  const others = chosen.filter((task) => task.key !== stays).map((task) => task.key)
  return (
    <PlanDialog
      board={board}
      title={isOpen ? `Merge ${first.key} with…` : `Merge ${plural(chosen.length, 'ticket')}`}
      description="One of them stays and takes in the others."
      plan={others.length > 0 ? { merge: { keys: others, into: stays } } : null}
      missing="Choose the other tickets."
      verb={`Merge ${chosen.length > 1 ? chosen.length : ''}`.trim()}
      onDone={() => onDone(`${others.join(', ')} merged into ${stays}`)}
      {...rest}
    >
      {isOpen && <TicketPicker tasks={all.filter((task) => task.key !== first.key && !isClosed(task.state))} picked={picked} onPicked={setPicked} />}
      {chosen.length > 1 && <Radios legend="Which one stays?" options={chosen.map((task) => ({ value: task.key, label: <Name of={task} /> }))} value={stays} onChange={setInto} />}
    </PlanDialog>
  )
}

type Original = 'close' | 'keep' | 'hold'

/** So many parts one split can make. */
const MOST_PARTS = 20

function SplitDialog({ task, text, board, onDone, all: _all, ...rest }: Common & { task: Task; text: string }) {
  const count = useRef(0)
  const lineOf = (title: string) => ({ id: ++count.current, title })
  const [parts, setParts] = useState(() => {
    const found = partsIn(text)
    return (found.length > 0 ? found : ['', '']).map(lineOf)
  })
  const [first] = useState(() => parts.map(({ title }) => title).join('\n'))
  const [original, setOriginal] = useState<Original>('close')
  const titles = parts.map(({ title }) => title.trim()).filter(Boolean)
  const least = original === 'close' ? 2 : 1
  const holder = board.parent.toLowerCase()
  return (
    <PlanDialog
      board={board}
      title={`Split ${task.key}`}
      description={task.title}
      plan={titles.length >= least ? { split: { key: task.key, original, parts: titles.map((title) => ({ title })) } } : null}
      missing={`Name at least ${plural(least, 'new ticket')}.`}
      isDirty={parts.map(({ title }) => title).join('\n') !== first}
      typed={titles}
      verb={`Split into ${titles.length || ''}`.trim()}
      onDone={(look) => onDone(`${task.key} split into ${ticketsIn(look)}`)}
      {...rest}
    >
      <div className="space-y-2">
        <p className={labelLook}>New tickets</p>
        {parts.map((part, i) => (
          <div key={part.id} className="flex gap-1.5">
            <input
              aria-label={`Title of new ticket ${i + 1}`}
              autoFocus={i === 0}
              className={fieldLook}
              value={part.title}
              onChange={(event) => setParts(parts.map((one) => (one === part ? { ...one, title: event.target.value } : one)))}
            />
            {parts.length > 1 && (
              <Tip label="Leave this one out">
                <Button type="button" variant="ghost" className="min-tap-44 h-auto shrink-0 px-3" aria-label={`Leave out new ticket ${i + 1}`} onClick={() => setParts(parts.filter((one) => one !== part))}>
                  <X aria-hidden="true" className="h-4 w-4" />
                </Button>
              </Tip>
            )}
          </div>
        ))}
        {parts.length < MOST_PARTS && (
          <Button type="button" variant="outline" size="sm" className="min-tap-44" onClick={() => setParts([...parts, lineOf('')])}>
            <Plus aria-hidden="true" className="mr-1 h-4 w-4" />
            One more
          </Button>
        )}
      </div>
      <Radios<Original>
        legend={`What becomes of ${task.key}?`}
        options={[
          { value: 'close', label: 'Close it', about: 'It leads to the new ones.' },
          { value: 'keep', label: 'Keep it', about: 'It stays open beside them.' },
          { value: 'hold', label: `Make it the ${holder} of the new ones` },
        ]}
        value={original}
        onChange={setOriginal}
      />
    </PlanDialog>
  )
}

const OUT = 'out'

function MoveDialog({ tasks, to, all, board, onDone, ...rest }: Common & { tasks: Task[]; to?: Task }) {
  const holder = board.parent.toLowerCase()
  const keys = tasks.map((task) => task.key)
  const epics = [...(to && !all.some((task) => task.key === to.key) ? [to] : []), ...all.filter((task) => task.is_epic && !isClosed(task.state) && !keys.includes(task.key))]
  const [target, setTarget] = useState(to?.key)
  const isIn = tasks.some((task) => task.parent)
  const what = tasks.length === 1 ? tasks[0].key : plural(tasks.length, 'ticket')
  return (
    <PlanDialog
      board={board}
      title={`Move ${what}`}
      description={`Into another ${holder}, behind what it holds.`}
      plan={target ? { move: { keys, to: target === OUT ? '' : target } } : null}
      missing={epics.length > 0 || isIn ? 'Choose where to.' : `There is no open ${holder} in the list.`}
      verb="Move"
      onDone={() => onDone(target === OUT ? `${what} taken out` : `${what} moved to ${target}`)}
      {...rest}
    >
      <Radios
        legend="Where to?"
        options={[...epics.map((task) => ({ value: task.key, label: <Name of={task} /> })), ...(isIn ? [{ value: OUT, label: `Out of its ${holder}` }] : [])]}
        value={target}
        onChange={setTarget}
      />
    </PlanDialog>
  )
}

function FillDialog({ epic, all, board, onDone, ...rest }: Common & { epic: Task }) {
  const [picked, setPicked] = useState<string[]>([])
  return (
    <PlanDialog
      board={board}
      title={`Add to ${epic.key}`}
      description={epic.title}
      plan={picked.length > 0 ? { move: { keys: picked, to: epic.key } } : null}
      missing="Choose the tickets that it is to hold."
      verb={`Add ${picked.length || ''}`.trim()}
      onDone={() => onDone(`${plural(picked.length, 'ticket')} added to ${epic.key}`)}
      {...rest}
    >
      <TicketPicker tasks={all.filter((task) => task.key !== epic.key && task.parent !== epic.key && !task.is_epic && !isClosed(task.state))} picked={picked} onPicked={setPicked} />
    </PlanDialog>
  )
}

/** The dialog for what the user wants. */
export function PlanDialogs({ wish, ...rest }: Common & { wish: PlanWish }) {
  switch (wish.kind) {
    case 'merge':
      return <MergeDialog tasks={wish.tasks} isOpen={wish.isOpen} {...rest} />
    case 'split':
      return <SplitDialog task={wish.task} text={wish.text} {...rest} />
    case 'move':
      return <MoveDialog tasks={wish.tasks} to={wish.to} {...rest} />
    case 'fill':
      return <FillDialog epic={wish.epic} {...rest} />
  }
}
