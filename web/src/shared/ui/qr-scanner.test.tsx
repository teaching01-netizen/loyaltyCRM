import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { QrScanner } from './qr-scanner'

afterEach(() => {
  vi.unstubAllGlobals()
  Reflect.deleteProperty(navigator, 'mediaDevices')
})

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

  it('closes on the close button without scanning', async () => {
    const onClose = vi.fn()
    const onScanned = vi.fn()
    render(<QrScanner open onClose={onClose} onScanned={onScanned} />)
    fireEvent.click(await screen.findByRole('button', { name: 'Close' }))
    expect(onClose).toHaveBeenCalledTimes(1)
    expect(onScanned).not.toHaveBeenCalled()
  })
})
