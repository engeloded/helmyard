import { Link } from '@tanstack/react-router'
import { AppWindow, Download, ExternalLink, LogOut, Moon, MoreHorizontal, Sun } from 'lucide-react'
import { daemonWords } from '@/components/DaemonBadge'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { useTheme } from '@/components/ui/theme-provider'
import { Tip } from '@/components/ui/tip'
import { useLogout } from '@/hooks/useLogout'
import { appWindows, openInNewWindow } from '@/lib/newWindow'
import { newTab } from '@/lib/servers'
import type { InstallPromptState } from '@/lib/useInstallPrompt'
import type { NavItem } from '@/routes/Nav'
import { useShell } from '@/routes/shellContext'

const ITEM = 'min-tap-44 gap-2.5'
const ICON = 'h-4 w-4 shrink-0 text-muted-foreground'

/** MoreMenu is what is seldom needed. `pages` are those that a collapsed sidebar has no room for. */
export function MoreMenu({ install, pages = [], side }: { install: InstallPromptState; pages?: NavItem[]; side: 'top' | 'right' }) {
  const { healthz, daemonStatus, usingPoll, toast } = useShell()
  const { mode, setTheme } = useTheme()
  const logOut = useLogout(toast)
  const other = mode === 'dark' ? 'light' : 'dark'
  const OtherMode = mode === 'dark' ? Sun : Moon
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Tip label="More" side={side}>
          <Button variant="ghost" size="icon" className="min-tap-44 shrink-0 text-muted-foreground" aria-label="More">
            <MoreHorizontal aria-hidden="true" className="h-5 w-5" />
          </Button>
        </Tip>
      </DropdownMenuTrigger>
      <DropdownMenuContent side={side} align="end" className="max-h-[80vh] min-w-52 max-w-72 overflow-y-auto">
        {pages.length > 0 && (
          <>
            {pages.map(({ to, label, icon: Icon }) => (
              <DropdownMenuItem key={to} asChild className={ITEM}>
                <Link to={to} activeOptions={{ exact: to === '/' }} activeProps={{ className: 'bg-accent' }}>
                  <Icon aria-hidden="true" className={ICON} />
                  {label}
                </Link>
              </DropdownMenuItem>
            ))}
            <DropdownMenuItem className={ITEM} onSelect={() => setTheme(other)}>
              <OtherMode aria-hidden="true" className={ICON} />
              Switch to {other} mode
            </DropdownMenuItem>
            <DropdownMenuSeparator />
          </>
        )}
        {appWindows(healthz).map(({ name, path }) => (
          <DropdownMenuItem key={name} className={ITEM} onSelect={() => openInNewWindow(path)}>
            <AppWindow aria-hidden="true" className={ICON} />
            New {name === 'Editor' ? 'editor' : name} window
          </DropdownMenuItem>
        ))}
        {(healthz?.servers ?? []).map(({ name, url }) => (
          <DropdownMenuItem key={name} asChild className={ITEM}>
            <a href={url} title={url} {...newTab}>
              <ExternalLink aria-hidden="true" className={ICON} />
              <span className="truncate">{name}</span>
              <span className="sr-only">, another server</span>
            </a>
          </DropdownMenuItem>
        ))}
        {install.available && (
          <DropdownMenuItem className={ITEM} onSelect={() => void install.onInstall()}>
            <Download aria-hidden="true" className={ICON} />
            Install app
          </DropdownMenuItem>
        )}
        <DropdownMenuItem className={ITEM} onSelect={() => void logOut()}>
          <LogOut aria-hidden="true" className={ICON} />
          Log out
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <p role="status" className="px-2.5 py-1.5 text-xs text-muted-foreground first-letter:uppercase">
          {daemonWords(daemonStatus, usingPoll)}
        </p>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
