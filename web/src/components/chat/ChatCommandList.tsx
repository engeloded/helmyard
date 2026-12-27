import { useEffect, useRef } from 'react'
import type { ChatCommand } from '@/api/types'
import { cn } from '@/lib/utils'
import type { Completion } from './chatCommands'

export const optionId = (list: string, n: number) => `${list}-${n}`

/** ChatCommandList offers commands above the message box, which keeps the focus. */
export function ChatCommandList({ id, completion, onChoose }: { id: string; completion: Completion; onChoose: (command: ChatCommand) => void }) {
  const { options, active } = completion
  const list = useRef<HTMLUListElement>(null)
  useEffect(() => {
    list.current?.children[active]?.scrollIntoView?.({ block: 'nearest' })
  }, [active, options.length])
  return (
    <ul
      ref={list}
      id={id}
      role="listbox"
      aria-label="Commands"
      // Where the text has a row of its own, see ownRow, the box below is higher.
      className="absolute inset-x-0 bottom-full z-20 mb-2 max-h-[min(15rem,calc(var(--chat-height)-5rem))] max-[479px]:[@container_(min-height:241px)]:max-h-[min(15rem,calc(var(--chat-height)-8rem))] overflow-y-auto overscroll-contain rounded-lg border border-input bg-card p-1 shadow-lg"
    >
      {options.map((command, n) => (
        <li
          key={command.name}
          id={optionId(id, n)}
          role="option"
          aria-selected={n === active}
          onMouseDown={(e) => e.preventDefault()} // the box keeps the focus
          onClick={() => onChoose(command)}
          className={cn('flex min-h-11 cursor-pointer flex-col justify-center rounded-md px-3 py-1 hover:bg-accent md:pointer-fine:min-h-9 md:pointer-fine:flex-row md:pointer-fine:items-center md:pointer-fine:justify-start md:pointer-fine:gap-3', n === active && 'bg-accent')}
        >
          <span className="max-w-full shrink-0 truncate text-sm font-medium">
            {command.name}
            {command.hint && <span className="font-normal text-muted-foreground"> {command.hint}</span>}
          </span>
          {command.description && <span className="min-w-0 truncate text-[13px] text-muted-foreground">{command.description}</span>}
        </li>
      ))}
    </ul>
  )
}
