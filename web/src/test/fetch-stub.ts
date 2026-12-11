import { vi } from 'vitest'

// Programmable fetch for client.ts: handler inspects (path, method) and
// returns the HTTP status + JSON body the real API would produce.
export type StubResponse = { status: number; body: unknown }
export type StubHandler = (
  path: string,
  method: string,
  body: unknown,
) => StubResponse | Promise<StubResponse>

export function stubFetch(handler: StubHandler) {
  const calls: { path: string; method: string; body: unknown }[] = []
  const fn = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url
    const path = url.replace(/^.*\/api\/v1/, '')
    const method = (init?.method ?? 'GET').toUpperCase()
    const body =
      init?.body instanceof FormData
        ? { file: '[form-data]' }
        : init?.body
          ? JSON.parse(init.body as string)
          : undefined
    calls.push({ path, method, body })
    const { status, body: responseBody } = await handler(path, method, body)
    return new Response(JSON.stringify(responseBody), {
      status,
      headers: { 'Content-Type': 'application/json' },
    })
  })
  vi.stubGlobal('fetch', fn)
  return { calls, fn }
}

export function problem(status: number, detail: string, code = 'VALIDATION') {
  return { status, body: { type: 'about:blank', title: 'Request failed', status, code, detail } }
}
