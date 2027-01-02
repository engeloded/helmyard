import type { SkillStatus } from '@/api/agentSkill'
import { Fold } from '@/components/Fold'
import { Button } from '@/components/ui/button'
import { useAgentSkill } from '@/hooks/useAgentSkill'
import { agentName } from '@/lib/agentNames'

const SAYS: Record<SkillStatus['state'], string> = {
  ok: 'Added',
  missing: 'Not added',
  old: 'Added, from another version of SessionBay',
  edited: 'Added, and edited by hand. A copy of your edits is kept if you replace or remove it',
  linked: 'Added through a link',
  blocked: 'Cannot be added',
}
const INSTALL: Partial<Record<SkillStatus['state'], string>> = { missing: 'Add', old: 'Update', edited: 'Replace' }

/** The optional skill that tells the agents how to use the sessionbay command. It costs tokens, so it says
 *  how many, and each agent gets it only on a click. */
export function AgentSkillCard() {
  const { skill, failure, busy, install, remove } = useAgentSkill()
  if (!failure && skill?.items.length === 0) return null // no agent here, which the hooks say already
  return (
    <section aria-labelledby="agent-skill-heading">
      <h3 id="agent-skill-heading" className="mb-1.5 px-1.5 text-sm font-medium text-muted-foreground">
        Skill for agents (optional)
      </h3>
      <div className="glass space-y-3 rounded-[1.375rem] p-4 text-sm">
        {failure && (
          <p role="alert" className="break-words text-destructive-text">
            {failure}
          </p>
        )}
        {!skill && !failure && <p className="text-muted-foreground">Looking at the skill…</p>}
        {skill && (
          <>
            <p>
              Tells an agent what SessionBay is and how to use its <code className="font-mono text-[13px]">sessionbay</code> command. It can then find, message and wait for your other sessions, and start or stop sessions, also without being asked. It is told to report progress only when you ask. Updates of SessionBay keep the skill current.
            </p>
            <p>
              <strong className="font-semibold">It uses tokens:</strong> about {skill.cost.always} in every session of the agent, also outside SessionBay, and about {skill.cost.used} more when the agent reads it. Each message to another session starts a turn there, and each session it starts has turns of its own, which use far more. SessionBay works the same without the skill.
            </p>
            {skill.items.some((item) => item.shared) && <p>A link makes one folder of both agents’ skills, so what you choose for one counts for both.</p>}
            <ul className="divide-y divide-border">
              {skill.items.map((item) => {
                const name = agentName(item.harness)
                const action = INSTALL[item.state]
                return (
                  <li key={item.harness} className="flex flex-wrap items-center gap-x-3 gap-y-2 py-3">
                    <div className="min-w-0 flex-1 basis-60">
                      <p className="break-words">
                        <span className="font-medium">{name}</span>
                        <span className="text-muted-foreground"> · {SAYS[item.state]}</span>
                      </p>
                      <p className="break-all font-mono text-xs text-muted-foreground">{item.path}</p>
                      {item.why && <p className="break-words text-muted-foreground">{item.why}</p>}
                    </div>
                    {action && (
                      <Button variant="outline" size="sm" className="min-tap-44" aria-label={`${action} the skill for ${name}`} disabled={busy} onClick={() => void install(item)}>
                        {action}
                      </Button>
                    )}
                    {['ok', 'old', 'edited'].includes(item.state) && (
                      <Button variant="ghost" size="sm" className="min-tap-44" aria-label={`Remove the skill for ${name}`} disabled={busy} onClick={() => void remove(item)}>
                        Remove
                      </Button>
                    )}
                  </li>
                )
              })}
            </ul>
            <Fold label="What it says">
              {() => <pre className="mt-1.5 max-h-80 overflow-auto whitespace-pre-wrap break-words rounded-lg bg-muted px-3 py-2 font-mono text-[13px]">{skill.text}</pre>}
            </Fold>
          </>
        )}
      </div>
    </section>
  )
}
