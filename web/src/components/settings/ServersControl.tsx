import { Plus, Trash2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Tip } from '@/components/ui/tip'
import type { Value } from '@/lib/config/configText'
import type { OtherServer } from '@/lib/servers'
import { cn } from '@/lib/utils'
import { inputClass } from './inputClass'

const KEYS = ['name', 'url']

/** Whether the rows can show all that the file says. */
export const areServers = (value: Value) =>
  Array.isArray(value) && value.every((item) => item instanceof Map && [...item].every(([key, text]) => KEYS.includes(key) && typeof text === 'string'))

function serversOf(value: Value | undefined): OtherServer[] {
  if (!Array.isArray(value)) return []
  return value.map((item) => {
    const text = (key: string) => (item instanceof Map ? String(item.get(key) ?? '') : '')
    return { name: text('name'), url: text('url') }
  })
}

interface ServersControlProps {
  id: string
  describedBy: string
  value: Value | undefined
  onSet: (value: Value | undefined) => void
}

/** One row for each server, with its name and its address. */
export function ServersControl({ id, describedBy, value, onSet }: ServersControlProps) {
  const servers = serversOf(value)
  const set = (next: OtherServer[]) => onSet(next.length > 0 ? next.map(({ name, url }) => new Map([['name', name], ['url', url]])) : undefined)
  const put = (at: number, change: Partial<OtherServer>) => set(servers.map((server, i) => (i === at ? { ...server, ...change } : server)))
  const plain = { spellCheck: false, autoCapitalize: 'none', autoCorrect: 'off', autoComplete: 'off' } as const
  return (
    <div id={id} role="group" aria-describedby={describedBy} className="space-y-2">
      {servers.map(({ name, url }, i) => (
        <div key={i} className="flex items-center gap-2">
          <div className="grid min-w-0 flex-1 gap-2 sm:grid-cols-[minmax(0,2fr)_minmax(0,3fr)]">
            <input aria-label={`Name of server ${i + 1}`} className={inputClass} value={name} placeholder="Name" onChange={(e) => put(i, { name: e.target.value })} {...plain} />
            <input
              aria-label={`Address of server ${i + 1}`}
              className={cn(inputClass, 'font-mono md:text-[13px]')}
              type="url"
              value={url}
              placeholder="https://helmyard.example.com"
              onChange={(e) => put(i, { url: e.target.value.trim() })}
              {...plain}
            />
          </div>
          <Tip label="Remove this server">
            <Button variant="ghost" size="sm" className="min-tap-44 h-9 w-9 shrink-0 p-0" aria-label={`Remove ${name || `server ${i + 1}`}`} onClick={() => set(servers.filter((_, at) => at !== i))}>
              <Trash2 aria-hidden="true" className="h-4 w-4" />
            </Button>
          </Tip>
        </div>
      ))}
      <Button variant="outline" size="sm" className="min-tap-44 gap-1.5" onClick={() => set([...servers, { name: '', url: '' }])}>
        <Plus aria-hidden="true" className="h-4 w-4" />
        Add server
      </Button>
    </div>
  )
}
