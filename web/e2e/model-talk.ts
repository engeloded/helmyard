import { expect } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { DESKTOP, PHONE, capturePane, claudeTalk, codexTalk, now, typeIn } from './chat-talk'
import { loadState } from './helpers'

// A session whose agent shows a message box and menus as the real ones do: see fake-model.py.

export const SCREENS = {
  phone: { ...PHONE, deviceScaleFactor: 2 },
  'phone on its side': { ...PHONE, deviceScaleFactor: 2, viewport: { width: 844, height: 390 } },
  desktop: { viewport: DESKTOP.viewport },
}
/** For looking at it: a folder in which each screen is stored. */
export const SHOTS = process.env.HELMYARD_E2E_SHOTS

export interface ModelTalk {
  id: string
  tmux: string
  file: string
  models: { first: string; second: string; hidden?: string; mode: string; limit: string }
  /** The agent's answer, after which its conversation has so many tokens. */
  answers: (tokens: number) => void
}

/** `leaves` gives a script with the commands that the agent has left running in its conversation. */
export async function start(agent: 'claude' | 'codex', leaves?: (conversation: string) => string): Promise<ModelTalk> {
  const talk = await (agent === 'claude' ? claudeTalk() : codexTalk())
  const { id, tmux, file } = talk
  const type = (text: string) => typeIn(tmux, text)
  const line = (entry: object) => talk.raw(`${JSON.stringify({ timestamp: now(), ...entry })}\n`)
  if (leaves) {
    const conversation = path.basename(file, '.jsonl').slice(-36)
    const script = path.join(loadState().home, `runs-${conversation}.sh`)
    fs.writeFileSync(script, leaves(conversation))
    type(`runs ${script}`)
  }
  if (agent === 'claude') {
    const say = (role: string, message: object, more = {}) => line({ type: role, uuid: randomUUID(), cwd: loadState().work, message: { role, ...message }, ...more })
    const answers = (tokens: number) =>
      say('assistant', { model: 'claude-opus-5-6', stop_reason: 'end_turn', content: [{ type: 'text', text: 'It is fixed.' }], usage: { input_tokens: 4, cache_read_input_tokens: tokens - 4 } }, { effort: 'medium' })
    say('user', { content: 'Two customers got the same bike. Fix it.' }, { permissionMode: 'bypassPermissions' })
    answers(84_000)
    type(`model ${file}`)
    await expect.poll(() => capturePane(tmux)).toContain('bypass permissions on')
    return { id, tmux, file, answers, models: { first: 'Opus 5.6', second: 'Haiku 5.5', hidden: 'Sonnet 5', mode: 'bypass permissions', limit: '367K' } }
  }
  const event = (payload: object) => line({ type: 'event_msg', payload })
  const answers = (tokens: number) => {
    event({ type: 'item_completed', item: { type: 'AgentMessage', id: randomUUID(), content: [{ type: 'Text', text: 'It is fixed.' }] } })
    event({ type: 'token_count', info: { last_token_usage: { total_tokens: tokens }, model_context_window: 475_000 } })
    event({ type: 'task_complete' })
  }
  event({ type: 'task_started' })
  line({ type: 'turn_context', payload: { model: 'gpt-6.2-sol', effort: 'medium', approval_policy: 'never', sandbox_policy: { type: 'danger-full-access' } } })
  event({ type: 'item_completed', item: { type: 'UserMessage', id: randomUUID(), content: [{ type: 'text', text: 'Two customers got the same bike. Fix it.' }] } })
  answers(84_000)
  type(`model ${file}`)
  await expect.poll(() => capturePane(tmux)).toContain('GPT-6.2 Sol medium')
  return { id, tmux, file, answers, models: { first: 'GPT-6.2 Sol', second: 'GPT-6.3 Astra', hidden: 'GPT-5.6 Luna', mode: 'full access, never asks', limit: '450K' } }
}
