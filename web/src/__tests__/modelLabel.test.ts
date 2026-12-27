import { expect, it } from 'vitest'
import { modelLabel } from '../lib/modelLabel'

it.each([
  ['Sonnet', 'Sonnet 5.6', 'Sonnet 5.6'],
  ['Opus (1M context)', 'Opus 5.6', 'Opus (1M context) · Opus 5.6'],
  ['Claude Sonnet 5.6', 'Sonnet 5.6', 'Claude Sonnet 5.6'],
  ['GPT-6.2 Sol', 'GPT-6.2 Sol', 'GPT-6.2 Sol'],
  ['team/fast-1', undefined, 'team/fast-1'],
])('calls %s that runs %s "%s"', (name, runs, label) => {
  expect(modelLabel(name, runs)).toBe(label)
})
