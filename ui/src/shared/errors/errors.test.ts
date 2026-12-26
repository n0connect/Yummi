import { existsSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import { AppError, codeOf, describeError, errorFromResponse, isAbort } from './errors'
import { SERVER_MESSAGES_TR } from './serverMessages'

const GO_REGISTRY = resolve('../orchestrator/internal/apperr/codes.go')
const OPENAPI_SPEC = resolve('./openapi.json')

describe('server messages', () => {
  it('matches every ServerErrorCode in the generated OpenAPI spec', () => {
    const spec = JSON.parse(readFileSync(OPENAPI_SPEC, 'utf8'))
    const codes: string[] = spec.components?.schemas?.ServerErrorCode?.enum ?? []
    expect(codes.length).toBeGreaterThan(50)
    expect(Object.keys(SERVER_MESSAGES_TR).sort()).toEqual([...codes].sort())
  })

  // The image build only sees ui/; CI and `make test` run on the whole checkout.
  it.skipIf(!existsSync(GO_REGISTRY))('has a text for every code of the Go registry and no others', () => {
    const registry = readFileSync(GO_REGISTRY, 'utf8')
    const codes = [...registry.matchAll(/define\("(OR-[A-Z]+-\d+)"/g)].map(match => match[1])
    expect(codes.length).toBeGreaterThan(50)
    expect(Object.keys(SERVER_MESSAGES_TR).sort()).toEqual(codes.sort())
  })
})

describe('errorFromResponse', () => {
  it('keeps the code of the server and the failure behind it', async () => {
    const body = {
      code: 'OR-GTW-009',
      title: 'The rule could not be added.',
      detail: 'connect to gateway',
      cause: { code: 'OR-GTW-001', title: 'The gateway cannot be reached.' }
    }
    const err = await errorFromResponse(new Response(JSON.stringify(body), { status: 502 }))
    expect(err.code).toBe('OR-GTW-009')
    const text = describeError(err)
    expect(text).toContain(SERVER_MESSAGES_TR['OR-GTW-009'])
    expect(text).toContain(SERVER_MESSAGES_TR['OR-GTW-001'])
    expect(text).toContain('(OR-GTW-001)')
    expect(text).not.toContain('connect to gateway')
  })

  it('shows which field was refused', () => {
    const err = new AppError('OR-REQ-011', 'HTTP 400', { code: 'OR-REQ-011', detail: 'url is required' })
    expect(describeError(err)).toContain('url is required')
  })

  it('never shows the page of a proxy', async () => {
    const err = await errorFromResponse(new Response('<html>502 nginx</html>', { status: 502 }))
    expect(err.code).toBe('UI-NET-002')
    expect(describeError(err)).not.toContain('nginx')
    expect(err.message).toContain('nginx')
  })
})

describe('foreign errors', () => {
  it('are unexpected, and an abort is no failure', () => {
    expect(codeOf(new Error('secret system text'))).toBe('UI-GEN-001')
    expect(describeError(new Error('secret system text'))).not.toContain('secret')
    expect(isAbort(new DOMException('stopped', 'AbortError'))).toBe(true)
    expect(isAbort(null)).toBe(false)
  })
})
