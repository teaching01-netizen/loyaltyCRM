import { useEffect, useRef, useState } from 'react'
import * as Dialog from '@radix-ui/react-dialog'
import { CameraIcon, Spinner } from './student'
import { tokenFromQrText } from '../qr-token'

type Phase = 'starting' | 'scanning' | 'unavailable' | 'denied' | 'failed' | 'unrelated'

// The in-app camera scanner. Its one job is the camera lifecycle: open the
// camera, decode frames until the teacher's code reads, hand the token up,
// and stop every track on the way out. What the token means (identity, scan,
// points) stays with the token page it navigates to.
//
// Unavailable is a first-class outcome, not an error afterthought: LINE's
// in-app browser and non-secure origins cannot open the camera here, and
// the phone's own camera on the same QR still lands on the same flow (B3).
export function QrScanner({
  open,
  onClose,
  onScanned,
}: {
  open: boolean
  onClose: () => void
  onScanned: (token: string) => void
}) {
  const [phase, setPhase] = useState<Phase>('starting')
  const [attempt, setAttempt] = useState(0)
  const videoRef = useRef<HTMLVideoElement>(null)
  const canvasRef = useRef<HTMLCanvasElement>(null)
  const opener = useRef<HTMLElement | null>(null)
  const scannedRef = useRef(onScanned)
  scannedRef.current = onScanned

  useEffect(() => {
    if (!open) return
    setPhase('starting')
    let cancelled = false
    let stream: MediaStream | null = null
    let raf = 0
    // The decoder loads only once a camera is actually open (below): it is
    // a fifth of the first-load bundle and most visits never scan.
    let decode: ((data: Uint8ClampedArray, width: number, height: number) => { data: string } | null) | null = null
    const stop = () => {
      stream?.getTracks().forEach((t) => t.stop())
      stream = null
    }
    const cleanup = () => {
      cancelled = true
      cancelAnimationFrame(raf)
      stop()
    }
    const unavailable = (error?: unknown) => {
      stop()
      const denied = error && typeof error === 'object' && 'name' in error && (error.name === 'NotAllowedError' || error.name === 'SecurityError')
      if (!cancelled) setPhase(denied ? 'denied' : error ? 'failed' : 'unavailable')
    }

    const tick = () => {
      try {
        readFrame()
      } catch (error) {
        unavailable(error)
      }
    }
    const readFrame = () => {
      if (cancelled) return
      const video = videoRef.current
      const canvas = canvasRef.current
      const ctx = canvas?.getContext('2d', { willReadFrequently: true })
      if (!ctx) return unavailable(new Error('Camera frame unavailable'))
      if (video && canvas && video.readyState >= 2 && video.videoWidth > 0) {
        canvas.width = video.videoWidth
        canvas.height = video.videoHeight
        ctx.drawImage(video, 0, 0, canvas.width, canvas.height)
        const frame = ctx.getImageData(0, 0, canvas.width, canvas.height)
        const code = decode ? decode(frame.data, frame.width, frame.height) : null
        const token = tokenFromQrText(code?.data ?? '')
        if (code && !token) setPhase('unrelated')
        if (token) {
          stop()
          scannedRef.current(token)
          return
        }
      }
      raf = requestAnimationFrame(tick)
    }

    if (!window.isSecureContext || !navigator.mediaDevices?.getUserMedia) {
      unavailable()
      return cleanup
    }
    navigator.mediaDevices.getUserMedia({ video: { facingMode: { ideal: 'environment' } }, audio: false })
      .then(async (s) => {
        stream = s
        if (cancelled) {
          stop()
          return
        }
        try {
          decode = (await import('jsqr')).default
        } catch (error) {
          unavailable(error)
          return
        }
        if (cancelled) return
        const video = videoRef.current
        if (!video) {
          unavailable()
          return
        }
        video.srcObject = s
        await video.play()
        if (cancelled) return
        setPhase('scanning')
        tick()
      })
      .catch(unavailable)

    return cleanup
  }, [open, attempt])

  if (!open) return null

  return (
    <Dialog.Root open onOpenChange={(next) => { if (!next) onClose() }}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-scanner bg-black" />
        <Dialog.Content
          aria-describedby={undefined}
          onOpenAutoFocus={() => {
            opener.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
          }}
          onCloseAutoFocus={(event) => {
            event.preventDefault()
            if (opener.current?.isConnected) opener.current.focus({ preventScroll: true })
          }}
          className="student-ui student-camera fixed inset-0 z-scanner overflow-y-auto overscroll-contain bg-black px-5 pb-[max(1.25rem,env(safe-area-inset-bottom))] pt-[max(1.25rem,env(safe-area-inset-top))] focus:outline-none"
        >
          <div className="mx-auto flex min-h-full w-full max-w-pocket flex-col text-white">
            <div className="flex items-center justify-between gap-3">
              <Dialog.Title className="text-lg font-semibold text-white">
                Scan your teacher's QR code
              </Dialog.Title>
              <Dialog.Close
                aria-label="Close"
                className="flex h-11 w-11 shrink-0 items-center justify-center rounded-full bg-white/15 focus-visible:outline-white"
              >
                <svg aria-hidden="true" width="20" height="20" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round">
                  <path d="m5 5 10 10M15 5 5 15"/>
                </svg>
              </Dialog.Close>
            </div>

            {phase === 'unavailable' || phase === 'failed' || phase === 'denied' ? (
              <div role="status" className="m-auto max-w-search py-10 text-center">
                <span className="mx-auto mb-5 flex h-14 w-14 items-center justify-center rounded-full bg-white/10 [&>svg]:size-7">
                  <CameraIcon />
                </span>
                <p className="text-lg font-semibold">Can't open the camera on this page</p>
                <p className="mt-2 text-base">
                  {phase === 'denied' ? 'Allow camera access in your browser settings, then try again.'
                    : phase === 'unavailable' ? 'This browser may not support scanning. In LINE, open the link in Safari or Chrome.'
                    : 'Close other apps using the camera and check your connection.'}
                </p>
                <button className="mt-3 min-h-touch rounded-xl bg-surface px-5 text-ink" onClick={() => { setPhase('starting'); setAttempt(n => n + 1) }}>Try again</button>
                <p className="mt-2 text-base leading-relaxed text-white/80">
                  Use your phone camera to scan your teacher’s QR code, then open the check-in link.
                </p>
              </div>
            ) : (
              <div className="my-auto py-4">
                <div className="relative mx-auto aspect-square w-full max-w-[min(60dvh,24rem)] overflow-hidden rounded-3xl bg-black">
                  <video ref={videoRef} muted playsInline className="h-full w-full object-cover" />
                  <canvas ref={canvasRef} className="hidden" aria-hidden="true" />
                  {phase === 'starting' && <div className="absolute inset-0 grid place-items-center"><Spinner /></div>}
                  <svg key={phase} aria-hidden="true" viewBox="0 0 100 100" fill="none" stroke="currentColor" strokeLinecap="round" strokeWidth=".95" className="pointer-events-none absolute inset-0 w-full animate-fade-in">
                    <path d="M6 17V11Q6 6 11 6H17M83 6H89Q94 6 94 11V17M94 83V89Q94 94 89 94H83M17 94H11Q6 94 6 89V83"/>
                  </svg>
                </div>
                <p role="status" className="mt-5 text-center text-base text-white/85">
                  {phase === 'starting' ? 'Opening camera…' : phase === 'unrelated' ? 'Not a Warwick check-in code. Keep scanning your teacher’s QR.' : 'Center the QR code in the frame.'}
                </p>
              </div>
            )}
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
