import { beforeEach, expect, test } from 'vitest'
import names from '../../../internal/legacy/names.json'
import { adoptStorage } from '@/lib/legacy'

beforeEach(() => localStorage.clear())

test('what was kept under the earlier name is copied once, and nothing of today is replaced', () => {
  localStorage.setItem(`${names.name}-theme`, 'light')
  localStorage.setItem(`${names.name}:back`, 'x')
  localStorage.setItem(`${names.name}-palette`, 'iris')
  localStorage.setItem('sessionbay-palette', 'fern')
  localStorage.setItem('unrelated', 'y')

  adoptStorage(localStorage)

  expect(localStorage.getItem('sessionbay-theme')).toBe('light')
  expect(localStorage.getItem('sessionbay:back')).toBe('x')
  expect(localStorage.getItem('sessionbay-palette')).toBe('fern')
  expect(localStorage.getItem(`${names.name}-theme`)).toBe('light')

  localStorage.removeItem('sessionbay-theme')
  adoptStorage(localStorage)
  expect(localStorage.getItem('sessionbay-theme')).toBeNull()
})
