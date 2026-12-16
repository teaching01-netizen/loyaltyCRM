import { onStudentGenerationChange } from './api/keys'
import { useEffect, useState, useSyncExternalStore } from 'react'

// One transient notice at a time. The pocket uses it for exactly one thing —
// undoing a bag cancellation — so the store stays deliberately tiny: show a
// message with one optional action, replace on the next show, auto-dismiss.
export type SnackbarAction = { label: string; onAction: () => void }
type SnackbarState = { id: number; message: string; action?: SnackbarAction } | null

const AUTO_DISMISS_MS = 6_000
let state: SnackbarState = null
let timer: ReturnType<typeof setTimeout> | undefined
const listeners = new Set<() => void>()

function emit() {
  for (const listener of listeners) listener()
}

function set(next: SnackbarState) {
  state = next
  if (timer) clearTimeout(timer)
  if (next) {
    timer = setTimeout(() => set(null), AUTO_DISMISS_MS)
  }
  emit()
}

export const snackbar = {
  show(message: string, action?: SnackbarAction) {
    set({ id: Date.now(), message, action })
  },
  dismiss() {
    set(null)
  },
}

onStudentGenerationChange(() => snackbar.dismiss())

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

export function SnackbarViewport() {
  const current = useSyncExternalStore(subscribe, () => state)
  const [display, setDisplay] = useState<{
    item: NonNullable<SnackbarState>
    leaving: boolean
  } | null>(null)

  // Enter and exit in CSS (animate-rise-in + a 180ms fade/rise-out), so
  // the motion library stays out of the entry chunk. The store clears
  // first; the snapshot keeps rendering through the exit, then unmounts.
  // Display is derived during render, not in an effect: the snackbar
  // must paint in the same commit the store changes. An effect's extra
  // frame loses a real race -- the cancel path patches the catalogue
  // (redeemed:false) and immediately refetches, and an Undo tapped a
  // frame late would read the refetched redeemed:true and be guarded
  // away in student-data.tsx.
  const [prevCurrent, setPrevCurrent] = useState(current)
  if (current !== prevCurrent) {
    setPrevCurrent(current)
    setDisplay(
      current
        ? { item: current, leaving: false }
        : display
          ? { item: display.item, leaving: true }
          : null,
    )
  }

  useEffect(() => {
    if (!display?.leaving) return
    const t = setTimeout(() => setDisplay(null), 180)
    return () => clearTimeout(t)
  }, [display?.leaving])

  useEffect(
    () => () => {
      if (timer) clearTimeout(timer)
    },
    [],
  )

  return (
    <div className="pointer-events-none fixed inset-x-0 bottom-24 z-toast flex justify-center px-5">
      {display ? (
        <div
          key={display.item.id}
          role="status"
          className={[
            'pointer-events-auto flex min-h-touch items-center gap-3 rounded-xl bg-ink py-1.5 pl-4 pr-1.5 text-base text-surface shadow-float',
            display.leaving
              ? 'translate-y-2 opacity-0 transition-[opacity,transform] duration-180 ease-out'
              : 'animate-rise-in',
          ].join(' ')}
        >
          <span className="leading-snug">{display.item.message}</span>
          {display.item.action ? (
            <button
              type="button"
              className="min-h-touch shrink-0 rounded-lg px-3 py-2 font-semibold text-tealsoft transition-colors hover:bg-surface/10"
              onClick={() => {
                if (display.item !== state) return
                snackbar.dismiss()
                display.item.action?.onAction()
              }}
            >
              <span>{display.item.action.label}</span>
            </button>
          ) : null}
        </div>
      ) : null}
    </div>
  )
}