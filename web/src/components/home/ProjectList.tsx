import { Link } from '@tanstack/react-router'
import { FolderGit2, Folder, GitBranch } from 'lucide-react'
import type { Project } from '@/api/types'
import type { Starter, useQuickStart } from '@/hooks/useQuickStart'
import { plural } from '@/lib/plural'
import { formatRelative } from '@/lib/relativeTime'
import { QuickStarts } from './QuickStarts'

/** The folders the user works in, each with what one click starts there. */
export function ProjectList({ projects, starters, quick }: { projects: Project[]; starters: Starter[]; quick: ReturnType<typeof useQuickStart> }) {
  return (
    <ul className="glass divide-y divide-border rounded-[1.375rem]">
      {projects.map((project) => {
        const Icon = project.branch ? FolderGit2 : Folder
        // Two folders can have one name.
        const place = projects.some((other) => other !== project && other.name === project.name) ? project.folder : project.name
        return (
          <li key={project.folder} aria-label={place} className="space-y-2 px-4 py-3">
            <div className="flex min-w-0 items-start gap-2.5">
              <Icon aria-hidden="true" className="mt-0.5 h-4 w-4 shrink-0 text-muted-foreground" />
              <div className="min-w-0 flex-1">
                <div className="flex min-w-0 items-baseline gap-2">
                  <Link
                    to="/history"
                    search={{ folder: project.folder }}
                    title={`The sessions of ${project.folder}`}
                    className="relative min-w-0 truncate text-[15px] font-semibold tracking-[-0.01em] underline-offset-2 after:absolute after:-inset-x-2 after:-top-3 after:h-11 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                  >
                    {project.name}
                  </Link>
                  {project.key && <span className="shrink-0 text-xs text-muted-foreground">{project.key}</span>}
                </div>
                <div className="flex min-w-0 flex-wrap gap-x-3 text-xs text-muted-foreground">
                  {project.branch && (
                    <span className="flex min-w-0 max-w-full items-center gap-1">
                      <GitBranch aria-label="branch" className="h-3 w-3 shrink-0" />
                      <span className="truncate font-mono" title={project.branch}>{project.branch}</span>
                    </span>
                  )}
                  {project.live > 0 && <span className="text-foreground">{project.live} live</span>}
                  {project.last_used ? (
                    <span>
                      {plural(project.sessions, 'session')}, {formatRelative(project.last_used)}
                    </span>
                  ) : (
                    <span>not used yet</span>
                  )}
                </div>
              </div>
            </div>
            <QuickStarts starters={starters} folder={project.folder} place={place} quick={quick} />
          </li>
        )
      })}
    </ul>
  )
}
