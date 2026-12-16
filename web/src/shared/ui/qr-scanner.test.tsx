import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { QrScanner } from './qr-scanner'

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  Reflect.deleteProperty(navigator, 'mediaDevices')
})

const decode = vi.hoisted(() => vi.fn())
vi.mock('jsqr', () => ({ default: decode }))

describe('QrScanner', () => {
  it('renders nothing when closed', () => {
    render(<QrScanner open={false} onClose={() => {}} onScanned={() => {}} />)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('falls back to the phone camera guidance when no camera API exists', async () => {
    render(<QrScanner open onClose={() => {}} onScanned={() => {}} />)
    expect(await screen.findByText(/Can't open the camera/)).toBeInTheDocument()
    expect(screen.getByText(/Use your phone camera to scan/)).toBeInTheDocument()
  })

  it('falls back the same way when permission is denied', async () => {
    Object.defineProperty(navigator, 'mediaDevices', {
      configurable: true,
      value: { getUserMedia: vi.fn().mockRejectedValue(new Error('denied')) },
    })
    render(<QrScanner open onClose={() => {}} onScanned={() => {}} />)
    expect(await screen.findByText(/Can't open the camera/)).toBeInTheDocument()
  })

  it('explains denied permission and retries without closing, then reports unrelated QR codes', async () => {
    vi.stubGlobal('isSecureContext', true)
    const camera = vi.fn().mockRejectedValueOnce(new DOMException('denied', 'NotAllowedError'))
      .mockResolvedValue({ getTracks: () => [] })
    Object.defineProperty(navigator, 'mediaDevices', { configurable: true, value: { getUserMedia: camera } })
    vi.spyOn(HTMLVideoElement.prototype, 'play').mockResolvedValue()
    vi.spyOn(HTMLVideoElement.prototype, 'videoWidth', 'get').mockReturnValue(10)
    vi.spyOn(HTMLMediaElement.prototype, 'readyState', 'get').mockReturnValue(3)
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({
      drawImage() {}, getImageData: () => ({ data: [], width: 10, height: 10 }),
    } as unknown as CanvasRenderingContext2D)
    decode.mockReturnValue({ data: 'https://example.com/' })
    const scanned = vi.fn()
    render(<QrScanner open onClose={() => {}} onScanned={scanned} />)
    expect(await screen.findByText(/camera access/i)).toBeVisible()
    fireEvent.click(screen.getByText('Try again'))
    expect(await screen.findByText(/not a Warwick/i)).toBeVisible()
    expect(camera).toHaveBeenCalledTimes(2)
    expect(scanned).not.toHaveBeenCalled()
    decode.mockReturnValue({ data: 'https://example.com/checkin/Abc1234' })
    await waitFor(() => expect(scanned).toHaveBeenCalledWith('Abc1234'))
  })
  it('dismisses with Escape and releases a late camera stream', async () => {
    vi.stubGlobal('isSecureContext', true)
    const stop = vi.fn()
    let resolve!: (stream: MediaStream) => void
    const camera = new Promise<MediaStream>(done => { resolve = done })
    Object.defineProperty(navigator, 'mediaDevices', {
      configurable: true, value: { getUserMedia: () => camera },
    })
    const close = vi.fn()
    const scanner = render(<QrScanner open onClose={close} onScanned={() => {}} />)
    fireEvent.keyDown(await screen.findByRole('button', { name: 'Close' }), { key: 'Escape' })
    expect(close).toHaveBeenCalledOnce()
    scanner.unmount()
    resolve({ getTracks: () => [{ stop }] } as unknown as MediaStream)
    await camera
    expect(stop).toHaveBeenCalledOnce()
  })

  it('closes on the close button without scanning', async () => {
    const onClose = vi.fn()
    const onScanned = vi.fn()
    render(<QrScanner open onClose={onClose} onScanned={onScanned} />)
    fireEvent.click(await screen.findByRole('button', { name: 'Close' }))
    expect(onClose).toHaveBeenCalledTimes(1)
    expect(onScanned).not.toHaveBeenCalled()
  })
})
