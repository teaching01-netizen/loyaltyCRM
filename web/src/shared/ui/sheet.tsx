import type { ReactNode } from 'react'
import * as Dialog from '@radix-ui/react-dialog'

// The reward detail sheet, in its own module on purpose: Radix Dialog is
// heavy, and the pocket shell (tabs, home) must not pay for it before a
// student opens a reward. Only the spending panels import this.
export function Sheet({
  open,
  onOpenChange,
  title,
  trigger,
  children,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: string
  trigger?: ReactNode
  children: ReactNode
}) {
  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      {trigger ? <Dialog.Trigger asChild>{trigger}</Dialog.Trigger> : null}
      <Dialog.Portal>
        <Dialog.Overlay className="student-ui fixed inset-0 z-overlay bg-black/70 data-[state=open]:animate-fade-in data-[state=closed]:animate-fade-out" />
        <Dialog.Content aria-describedby={undefined} className="student-ui student-sheet fixed inset-x-0 bottom-0 z-sheet mx-auto max-h-[92dvh] max-w-pocket overflow-y-auto overscroll-contain rounded-t-3xl bg-surface p-5 pb-[max(1.25rem,env(safe-area-inset-bottom))] shadow-sheet focus:outline-none data-[state=open]:animate-dialog-in data-[state=closed]:animate-dialog-out">
          <div className="mb-4 flex items-center justify-between gap-3">
            <Dialog.Title className="text-xl font-semibold text-ink">{title}</Dialog.Title>
            <Dialog.Close aria-label="Close" className="flex size-11 shrink-0 items-center justify-center rounded-full bg-subtle text-secondary">
              <svg aria-hidden="true" width="20" height="20" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round">
                <path d="M5 5l10 10M15 5 5 15" />
              </svg>
            </Dialog.Close>
          </div>
          {children}
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
