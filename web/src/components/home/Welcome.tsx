import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { Circle, CircleCheck } from 'lucide-react'
import { Button } from '@/components/ui/button'
import type { Agents, Healthz, Project } from '@/api/types'
import type { Starter, useQuickStart } from '@/hooks/useQuickStart'
import type { SectionId } from '@/lib/config/sections'
import { hasTasks } from '@/lib/navigation'
import { ProjectList } from './ProjectList'
import { QuickStarts } from './QuickStarts'

function Step({ done, title, children }: { done: boolean; title: string; children: ReactNode }) {
  const Icon = done ? CircleCheck : Circle
  return (
    <li className="flex gap-3 px-4 py-3">
      <Icon aria-label={done ? 'done' : 'not yet'} className={done ? 'mt-0.5 h-5 w-5 shrink-0 text-success' : 'mt-0.5 h-5 w-5 shrink-0 text-muted-foreground'} />
      <div className="min-w-0 space-y-0.5">
        <p className="text-[15px] font-medium">{title}</p>
        <div className="break-words text-sm text-muted-foreground">{children}</div>
      </div>
    </li>
  )
}

const code = (text: string) => <code className="font-mono text-foreground">{text}</code>

interface WelcomeProps {
  healthz: Healthz | null
  agents: Agents | null
  projects: Project[]
  starters: Starter[]
  quick: ReturnType<typeof useQuickStart>
  onLaunch: () => void
}

/** Welcome is the home page before the first session: what to start, and what of the setup is done. */
export function Welcome({ healthz, agents, projects, starters, quick, onLaunch }: WelcomeProps) {
  const folder = healthz?.default_cwd
  const used = [...new Set(agents?.items.map((a) => a.harness) ?? [])]
  const unhooked = used.filter((harness) => healthz?.hooks?.[harness] === false)
  const push = Boolean(healthz?.alerts?.push)
  const phone = push || Boolean(healthz?.alerts?.ntfy)
  return (
    <div className="grid items-start gap-x-5 gap-y-6 lg:grid-cols-2">
      <section aria-label="Start your first session" className="glass space-y-4 rounded-[1.375rem] px-5 py-5">
        <div className="space-y-1">
          <h2 className="text-xl font-semibold tracking-[-0.02em]">Start your first session</h2>
          <p className="text-sm text-muted-foreground">
            It opens in its own terminal and goes on when you close this page. The agent waits for your first message.
          </p>
        </div>
        {folder && <QuickStarts starters={starters} folder={folder} place={folder} quick={quick} large />}
        <p className="text-sm text-muted-foreground">
          {folder && <>These open in <span className="break-all font-mono text-foreground">{folder}</span>. </>}
          <Button variant="link" className="h-auto p-0 underline" onClick={onLaunch}>
            Choose the folder, the model and the first message
          </Button>
        </p>
      </section>
      <section aria-label="Your setup">
        <h2 className="sr-only">Your setup</h2>
        <ul className="glass divide-y divide-border rounded-[1.375rem]">
          <Step done={used.length > 0 && unhooked.length === 0} title="Know when a session needs you">
            {unhooked.length > 0 ? (
              <>
                The hooks of {unhooked.join(' and ')} are not installed. <PageLink>Install them in the setup</PageLink>
              </>
            ) : (
              'The hooks of your agents are installed.'
            )}
          </Step>
          <Step done={phone} title="Alerts on your phone">
            {push ? (
              'Web push is on. Turn it on for a device from the bell on that device.'
            ) : phone ? (
              'Alerts go to your ntfy topic.'
            ) : (
              <PageLink section="notifications">
                Turn on ntfy or web push in the settings
              </PageLink>
            )}
          </Step>
          {(healthz?.jira || hasTasks(healthz)) && (
            <Step done={hasTasks(healthz)} title="Start from your tickets">
              {hasTasks(healthz) ? 'Your tickets are under Tasks.' : <PageLink section="projects">Connect Jira in the settings</PageLink>}
            </Step>
          )}
          <Step done={Boolean(healthz?.editor?.installed)} title="VS Code in the browser">
            {healthz?.editor?.installed ? 'It is under Editor, and opens the folder of any session.' : <>Optional. Run {code('sessionbay editor install')} to add it.</>}
          </Step>
        </ul>
        <p className="px-1.5 pt-2 text-xs text-muted-foreground">{code('sessionbay doctor')} checks all of it, and runs each agent once.</p>
      </section>
      {projects.length > 0 && (
        <section aria-label="Projects" className="lg:col-span-2">
          <h2 className="mb-1.5 px-1.5 text-sm font-medium text-muted-foreground">Projects</h2>
          <ProjectList projects={projects} starters={starters} quick={quick} />
        </section>
      )}
    </div>
  )
}

/** Leads to a section of the Settings, or to the setup. */
function PageLink({ section, children }: { section?: SectionId; children: ReactNode }) {
  const look = 'inline-flex min-tap-44 items-center text-foreground underline underline-offset-2'
  return section ? (
    <Link to="/settings/$section" params={{ section }} className={look}>
      {children}
    </Link>
  ) : (
    <Link to="/setup" className={look}>
      {children}
    </Link>
  )
}
