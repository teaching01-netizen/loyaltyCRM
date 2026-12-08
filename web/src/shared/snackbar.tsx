import { useEffect, useSyncExternalStore } from 'react'
import { AnimatePresence, motion } from 'motion/react'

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

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

export function SnackbarViewport() {
  const current = useSyncExternalStore(subscribe, () => state)

  useEffect(
    () => () => {
      if (timer) clearTimeout(timer)
    },
    [],
  )

  return (
    <div className="pointer-events-none fixed inset-x-0 bottom-24 z-50 flex justify-center px-5">
      <AnimatePresence>
        {current ? (
          <motion.div
            key={current.id}
            role="status"
            initial={{ opacity: 0, y: 8 }}
            animate={{ opacity: 1, y: 0 }}
            exit={{ opacity: 0, y: 8 }}
            transition={{ duration: 0.18, ease: 'easeOut' }}
            className="pointer-events-auto flex min-h-[44px] items-center gap-3 rounded-xl bg-ink py-1.5 pl-4 pr-1.5 text-base text-surface shadow-lg"
          >
            <span lang="th" className="leading-snug">
              {current.message}
            </span>
            {current.action ? (
              <button
                type="button"
                className="min-h-[44px] shrink-0 rounded-lg px-3 py-2 font-semibold text-bluesoft transition-colors hover:bg-surface/10"
                onClick={() => {
                  current.action?.onAction()
                  snackbar.dismiss()
                }}
              >
                <span lang="th">{current.action.label}</span>
              </button>
            ) : null}
          </motion.div>
        ) : null}
      </AnimatePresence>
    </div>
  )
}
