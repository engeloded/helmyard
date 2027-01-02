import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import type { AgentSkill, SkillStatus } from '../api/agentSkill'
import { APIError } from '../api/types'
import { AgentSkillCard } from '../components/setup/AgentSkillCard'

const api = vi.hoisted(() => ({ getAgentSkill: vi.fn(), installAgentSkill: vi.fn(), removeAgentSkill: vi.fn() }))
vi.mock('../api/agentSkill', () => api)

const item = (harness: 'claude' | 'codex', state: SkillStatus['state'], why?: string): SkillStatus => ({ harness, state, why, path: `/h/.${harness}/SKILL.md` })
const skill = (...items: SkillStatus[]): AgentSkill => ({ items, text: 'the whole text', cost: { always: 90, used: 410 } })
const button = (name: string) => screen.queryByRole('button', { name })

beforeEach(() => Object.values(api).forEach((mock) => mock.mockReset()))

describe('AgentSkillCard', () => {
  it('says what it costs and shows the text before anything is added', async () => {
    api.getAgentSkill.mockResolvedValue(skill(item('claude', 'missing'), item('codex', 'missing')))
    render(<AgentSkillCard />)
    expect(await screen.findByText(/about 90 in every session of the agent, also outside SessionBay, and about 410 more/)).toBeInTheDocument()
    expect(screen.queryByText('the whole text')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'What it says' }))
    expect(screen.getByText('the whole text')).toBeInTheDocument()
    expect(api.installAgentSkill).not.toHaveBeenCalled()
  })

  it('is added and removed for one agent alone', async () => {
    const [claude, codex] = [item('claude', 'missing'), item('codex', 'missing')]
    api.getAgentSkill.mockResolvedValue(skill(claude, codex))
    api.installAgentSkill.mockResolvedValue(skill(item('claude', 'ok'), codex))
    api.removeAgentSkill.mockResolvedValue(skill(claude, codex))
    render(<AgentSkillCard />)
    fireEvent.click(await screen.findByRole('button', { name: 'Add the skill for Claude Code' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Remove the skill for Claude Code' }))
    expect(await screen.findByRole('button', { name: 'Add the skill for Claude Code' })).toBeInTheDocument()
    expect(api.installAgentSkill).toHaveBeenCalledExactlyOnceWith(claude)
    expect(api.removeAgentSkill).toHaveBeenCalledExactlyOnceWith(item('claude', 'ok'))
  })

  it('offers what fits the state', async () => {
    api.getAgentSkill.mockResolvedValue(skill(item('claude', 'old'), item('codex', 'blocked', 'another skill is there')))
    render(<AgentSkillCard />)
    expect(await screen.findByText('another skill is there')).toBeInTheDocument()
    expect(button('Update the skill for Claude Code')).not.toBeNull()
    expect(button('Remove the skill for Claude Code')).not.toBeNull()
    expect(screen.queryByRole('button', { name: /Codex/ })).toBeNull()
  })

  it('leaves a link alone and says when one file is for both', async () => {
    api.getAgentSkill.mockResolvedValue(skill({ ...item('claude', 'linked', 'it is a link of yours'), shared: true }))
    render(<AgentSkillCard />)
    expect(await screen.findByText('it is a link of yours')).toBeInTheDocument()
    expect(screen.getByText(/counts for both/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Claude Code/ })).toBeNull()
  })

  it('looks again when the file changed meanwhile', async () => {
    api.getAgentSkill.mockResolvedValue(skill(item('claude', 'missing')))
    api.installAgentSkill.mockRejectedValue(new APIError('no', 409, { reason: 'skill_changed' }))
    render(<AgentSkillCard />)
    fireEvent.click(await screen.findByRole('button', { name: 'Add the skill for Claude Code' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Look at it again')
    expect(api.getAgentSkill).toHaveBeenCalledTimes(2)
  })

  it('is not there without an agent', async () => {
    api.getAgentSkill.mockResolvedValue(skill())
    const { container } = render(<AgentSkillCard />)
    await vi.waitFor(() => expect(container).toBeEmptyDOMElement())
  })
})
