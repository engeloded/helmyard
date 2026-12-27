import type { Session } from '@/api/types'

type Ended = Pick<Session, 'agent_exited' | 'exit_code'>

/** The status of an agent that the user ended with Ctrl+C. */
const INTERRUPTED = 130

/** Whether the agent ended with an error. */
export const agentFailed = ({ agent_exited, exit_code }: Ended) => agent_exited && Boolean(exit_code) && exit_code !== INTERRUPTED

/** How the agent ended, in a sentence without its full stop. */
export const agentEndWords = (session: Ended) => (agentFailed(session) ? `The agent ended with status ${session.exit_code}` : 'The agent has ended')
