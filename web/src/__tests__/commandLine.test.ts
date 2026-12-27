import { describe, expect, it } from 'vitest'
import { joinCommand, splitCommand } from '../lib/commandLine'

describe('command lines', () => {
  it('splits as a shell would, and shows the words back', () => {
    expect(splitCommand('  "/a b/c"  \'d e\' f\\ g "h\\"i" "" $HOME ')).toEqual({ words: ['/a b/c', 'd e', 'f g', 'h"i', '', '$HOME'], open: false })
    expect(splitCommand('a "b c')).toEqual({ words: ['a', 'b c'], open: true })
    for (const words of [['wrapper', '--harness', 'claude'], ['/a b/c', 'say "hi"', '', "it's", 'back\\slash']]) {
      expect(splitCommand(joinCommand(words))).toEqual({ words, open: false })
    }
    expect(joinCommand(['wrapper', '--fast'])).toBe('wrapper --fast')
  })
})
