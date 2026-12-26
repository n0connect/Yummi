import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import { clean } from './logger'

// Read, not imported: the image of the UI is built without the folder around ui/, and
// its type check covers this file.
const samples = JSON.parse(readFileSync(resolve('../shared/secrets/testdata/samples.json'), 'utf8')) as {
  hidden: string[]
  shown: string[]
}

describe('clean', () => {
  it('hides credentials wherever they turn up', () => {
    const text = clean('api_key=abc123 {"token":"t0p"} Authorization: Bearer abcdefghijklmnopqrst sk-or-v1-0123456789abcdef')
    for (const secret of ['abc123', 't0p', 'abcdefghijklmnopqrst', '0123456789abcdef']) {
      expect(text).not.toContain(secret)
    }
  })

  it('knows the same credentials as the other programs', () => {
    for (const secret of samples.hidden) expect(clean(`a ${secret} b`)).toBe('a [redacted] b')
    for (const text of samples.shown) expect(clean(text)).toBe(text)
  })

  it('keeps one entry on one line and within bounds', () => {
    expect(clean('a\n[ ERROR ] forged\u001b[2J')).toBe('a\\x0a[ ERROR ] forged\\x1b[2J')
    expect(clean('x'.repeat(5000)).length).toBeLessThan(2100)
  })

  it('leaves ordinary text alone', () => {
    expect(clean('HTTP 404 Bu görev yok.')).toBe('HTTP 404 Bu görev yok.')
  })
})
