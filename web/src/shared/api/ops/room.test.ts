import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../../../test/fetch-stub'
import { restartRoomQR, rotateRoomQR } from './room'

describe('room QR operations', () => {
  it('restart posts to the restart endpoint, not rotate', async () => {
    const { calls } = stubFetch((path, method) => {
      if (method === 'POST' && path === '/sessions/7/qr/restart') {
        return { status: 200, body: {} }
      }
      return problem(404, 'unexpected call')
    })
    await restartRoomQR(7)
    expect(calls).toEqual([{ path: '/sessions/7/qr/restart', method: 'POST', body: undefined }])
  })

  it('rotate posts to the rotate endpoint', async () => {
    const { calls } = stubFetch((path, method) => {
      if (method === 'POST' && path === '/sessions/7/qr/rotate') {
        return { status: 200, body: {} }
      }
      return problem(404, 'unexpected call')
    })
    await rotateRoomQR(7)
    expect(calls[0]?.path).toBe('/sessions/7/qr/rotate')
  })
})
