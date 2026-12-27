import { describe, expect, it } from 'vitest'
import { plainText } from '@/lib/cleanText'

// internal/harness/clean_test.go holds the same cases.
describe('plainText', () => {
  it.each([
    ['plain\ttext\nhere ✔ 漢字', 'plain\ttext\nhere ✔ 漢字'],
    ['a\r\nb\rc', 'a\nb\nc'],
    ['\u001b[1;32mok\u001b[0m \u001b[2K\u001b[?25hdone', 'ok done'],
    ['\u009b31mred\u009b0m', 'red'],
    ['\u001b]0;title\u0007a \u001b]8;;http://x\u001b\\link\u001b]8;;\u001b\\', 'a link'],
    ['\u009d0;title\u009ca\u001bP1$r\u001b\\b', 'ab'],
    ['a\u001b(Bb\u001b=c\u001b7d', 'abcd'],
    ['a\u0000\u0003\u0004\u0007\u0008\u000b\u000c\u007f\u0085b', 'ab'],
    ['a\u001b[201~b', 'ab'],
    ['a\u009b201~b', 'ab'],
    ['a\u001b[20\u001b[201~1~b', 'a201~b'],
    ['a\u001b\u001b[201~[201~b', 'a[201~b'],
    ['a\u001b\u0000[201~b', 'a[201~b'],
    ['\u001b]0;never ended\nnext', '0;never ended\nnext'],
    ['a\u001b', 'a'],
    ['a\ud800b', 'a\ufffdb'],
  ])('cleans %j', (given, want) => expect(plainText(given)).toBe(want))
})
