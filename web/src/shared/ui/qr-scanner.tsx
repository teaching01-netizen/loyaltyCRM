import { useEffect, useRef, useState } from 'react'
import { tokenFromQrText } from '../qr-token'

type Phase = 'starting' | 'scanning' | 'unavailable'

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
  const videoRef = useRef<HTMLVideoElement>(null)
  const canvasRef = useRef<HTMLCanvasElement>(null)
  const scannedRef = useRef(onScanned)
  scannedRef.current = onScanned
  const closeRef = useRef(onClose)
  closeRef.current = onClose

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
      window.removeEventListener('keydown', onKey)
      stop()
    }
    const unavailable = () => {
      if (!cancelled) setPhase('unavailable')
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') closeRef.current()
    }
    window.addEventListener('keydown', onKey)

    const tick = () => {
      if (cancelled) return
      const video = videoRef.current
      const canvas = canvasRef.current
      const ctx = canvas?.getContext('2d', { willReadFrequently: true })
      if (video && canvas && ctx && video.readyState >= 2 && video.videoWidth > 0) {
        canvas.width = video.videoWidth
        canvas.height = video.videoHeight
        ctx.drawImage(video, 0, 0, canvas.width, canvas.height)
        const frame = ctx.getImageData(0, 0, canvas.width, canvas.height)
        const code = decode ? decode(frame.data, frame.width, frame.height) : null
        const token = tokenFromQrText(code?.data ?? '')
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
    navigator.mediaDevices
      .getUserMedia({ video: { facingMode: { ideal: 'environment' } }, audio: false })
      .then(async (s) => {
        stream = s
        if (cancelled) {
          stop()
          return
        }
        try {
          decode = (await import('jsqr')).default
        } catch {
          unavailable()
          return
        }
        if (cancelled) return
        const video = videoRef.current
        if (!video) {
          unavailable()
          return
        }
        video.srcObject = s
        await video.play().catch(() => unavailable())
        if (cancelled) return
        setPhase('scanning')
        tick()
      })
      .catch(unavailable)

    return cleanup
  }, [open])

  if (!open) return null

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label="Scan your teacher's QR code"
      className="fixed inset-0 z-scanner flex flex-col bg-ink/95 px-5 pb-[max(1.25rem,env(safe-area-inset-bottom))] pt-[max(1.25rem,env(safe-area-inset-top))]"
    >
      <div className="mx-auto flex w-full max-w-pocket flex-1 flex-col">
        <div className="flex items-center justify-between gap-3">
          <h2 className="text-base font-semibold text-surface">
            Scan your teacher's QR code
          </h2>
          <button
            type="button"
            autoFocus
            onClick={onClose}
            aria-label="Close"
            className="flex min-h-touch min-w-touch items-center justify-center px-3 text-base font-medium text-surface/80 transition-colors hover:text-surface"
          >
            <span>Close</span>
          </button>
        </div>

        {phase === 'unavailable' ? (
          <div className="flex flex-1 flex-col items-center justify-center text-center">
            <p className="text-md font-semibold text-surface">
              Can't open the camera on this page
            </p>
            <p className="mt-2 text-base leading-relaxed text-surface/75">
              Use your phone camera to scan the teacher's QR code and open the link — it takes you to check-in
            </p>
          </div>
        ) : (
          <>
            <div className="relative mt-6 aspect-square w-full overflow-hidden rounded-2xl bg-black">
              <video
                ref={videoRef}
                muted
                playsInline
                className="h-full w-full object-cover"
              />
              <canvas ref={canvasRef} className="hidden" aria-hidden="true" />
              <span aria-hidden="true" className="pointer-events-none absolute left-4 top-4 h-8 w-8 rounded-tl-lg border-l-[3px] border-t-[3px] border-surface/90" />
              <span aria-hidden="true" className="pointer-events-none absolute right-4 top-4 h-8 w-8 rounded-tr-lg border-r-[3px] border-t-[3px] border-surface/90" />
              <span aria-hidden="true" className="pointer-events-none absolute bottom-4 left-4 h-8 w-8 rounded-bl-lg border-b-[3px] border-l-[3px] border-surface/90" />
              <span aria-hidden="true" className="pointer-events-none absolute bottom-4 right-4 h-8 w-8 rounded-br-lg border-b-[3px] border-r-[3px] border-surface/90" />
            </div>
            <p className="mt-4 text-center text-base text-surface/80">
              {phase === 'starting' ? 'Opening camera…' : "Hold the code your teacher has open in the frame, clearly visible"}
            </p>
          </>
        )}
      </div>
    </div>
  )
}
