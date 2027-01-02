import type { AgentVersion } from '@/api/types'
import { agentName } from './agentNames'

/** What is said of an agent's program that came after the last one that SessionBay was tested with. */
export const newerText = ({ harness, version, tested }: AgentVersion) =>
  `${agentName(harness)} ${version} is newer than ${tested}, the last tested with this SessionBay: Chat may misread it.`
