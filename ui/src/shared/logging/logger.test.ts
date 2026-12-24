import { describe, expect, it } from 'vitest'
import { clean } from './logger'

describe('clean', () => {
  it('hides credentials wherever they turn up', () => {
    const text = clean('api_key=abc123 {"token":"t0p"} Authorization: Bearer abcdefghijklmnopqrst sk-or-v1-0123456789abcdef')
    for (const secret of ['abc123', 't0p', 'abcdefghijklmnopqrst', '0123456789abcdef']) {
      expect(text).not.toContain(secret)
    }
  })

  it('keeps one entry on one line and within bounds', () => {
    expect(clean('a\n[ ERROR ] forged\u001b[2J')).toBe('a\\x0a[ ERROR ] forged\\x1b[2J')
    expect(clean('x'.repeat(5000)).length).toBeLessThan(2100)
  })

  it('leaves ordinary text alone', () => {
    expect(clean('HTTP 404 Bu görev yok.')).toBe('HTTP 404 Bu görev yok.')
  })
})
