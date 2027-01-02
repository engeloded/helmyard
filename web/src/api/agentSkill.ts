import { change, get } from './client'
import type { Harness } from './types'

/** old: of another version of SessionBay. edited: changed by hand. linked: there through a link of the user, which is left alone. blocked: something else is at that place. */
type SkillState = 'ok' | 'missing' | 'old' | 'edited' | 'linked' | 'blocked'

export interface SkillStatus {
  harness: Harness
  path: string
  state: SkillState
  why?: string
  /** The other agent reads the same file. */
  shared?: boolean
}

/** The optional skill that tells the agents how to use the command of SessionBay. */
export interface AgentSkill {
  items: SkillStatus[]
  text: string
  /** About how many tokens it takes: in every session, and more in one that reads it. */
  cost: { always: number; used: number }
}

export const getAgentSkill = () => get<AgentSkill>('/agent-skill')

/** Both refuse when the skill is no longer as it was shown. */
export const installAgentSkill = ({ harness, state }: SkillStatus) => change<AgentSkill>('POST', '/agent-skill/install', { harness, state })
export const removeAgentSkill = ({ harness, state }: SkillStatus) => change<AgentSkill>('POST', '/agent-skill/remove', { harness, state })
