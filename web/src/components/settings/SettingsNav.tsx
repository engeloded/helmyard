import { Link } from '@tanstack/react-router'
import { Bell, Bot, ChevronRight, FileCode, FolderKanban, Globe, Keyboard, MonitorSmartphone, Server, SlidersHorizontal, type LucideIcon } from 'lucide-react'
import { SECTIONS, type SectionId } from '@/lib/config/sections'
import { cn } from '@/lib/utils'
import { Badge, type BadgeProps } from '@/components/ui/badge'

const ICONS: Record<SectionId, LucideIcon> = {
  general: SlidersHorizontal, keyboard: Keyboard, agents: Bot, projects: FolderKanban, notifications: Bell, servers: Server, network: Globe, remote: MonitorSmartphone, file: FileCode,
}

export type Mark = 'error' | 'edited' | 'todo'

const MARKS: Record<Mark, { text: string; variant: BadgeProps['variant']; className?: string }> = {
  error: { text: 'Error', variant: 'error' },
  edited: { text: 'Edited', variant: 'outline', className: 'border-primary/50 bg-primary/10' },
  todo: { text: 'To do', variant: 'warning' },
}

/** The sections: a panel at the left, and on a phone a list that leads into each. */
export function SettingsNav({ section, marks, className }: { section: SectionId; marks: Partial<Record<SectionId, Mark>>; className?: string }) {
  return (
    <nav aria-label="Settings" className={cn('space-y-3 md:sticky md:top-0 md:self-start', className)}>
      <ul className="glass rounded-[1.375rem] max-md:divide-y max-md:divide-border md:space-y-0.5 md:p-1.5">
        {SECTIONS.map(({ id, title, about }) => {
          const Icon = ICONS[id]
          const mark = marks[id] && MARKS[marks[id]]
          return (
            <li key={id}>
              <Link
                to="/settings/$section"
                params={{ section: id }}
                aria-label={mark ? `${title}, ${mark.text}` : title}
                aria-current={id === section ? 'page' : undefined}
                className="flex min-h-14 items-center gap-3 rounded-2xl px-4 py-2 text-sm font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring md:min-h-10 md:gap-2.5 md:px-3 md:text-muted-foreground md:hover:text-foreground md:aria-[current=page]:bg-accent md:aria-[current=page]:text-foreground"
              >
                <Icon aria-hidden="true" className="h-4 w-4 shrink-0" />
                <span className="min-w-0 flex-1">
                  {title}
                  <span className="block text-xs font-normal text-muted-foreground md:hidden">{about}</span>
                </span>
                {mark && <Badge variant={mark.variant} className={cn('shrink-0 px-1.5 py-0 text-[11px] leading-[1.125rem]', mark.className)}>{mark.text}</Badge>}
                <ChevronRight aria-hidden="true" className="h-4 w-4 shrink-0 text-muted-foreground md:hidden" />
              </Link>
            </li>
          )
        })}
      </ul>
      <p className="px-4 text-sm text-muted-foreground md:px-3 md:text-xs">
        <Link to="/setup" className="min-tap-44 text-foreground underline underline-offset-2">
          Open the setup
        </Link>{' '}
        to go through agents, shell, folders and address again.
      </p>
    </nav>
  )
}
