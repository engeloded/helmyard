import { describe, expect, it } from 'vitest'
import { isCommonName } from '../lib/loginAddress'

describe('isCommonName', () => {
  it.each(['localhost', 'LOCALHOST', 'helmyard.localhost', 'app.localhost', '127.0.0.1', '127.1.2.3', '[::1]'])('%s is one', (name) => {
    expect(isCommonName(name)).toBe(true)
  })
  it.each(['80bb0104217fba52c8158bddfaf83e0d.helmyard.localhost', '10.8.0.20', '[fd00::1]', 'helmyard.example.com', 'localhost.example.com', '127.0.0.1.example.com', 'my-server'])(
    '%s is none', (name) => { expect(isCommonName(name)).toBe(false) })
})
