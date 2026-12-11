import type { ReactNode } from 'react'
import * as Dialog from '@radix-ui/react-dialog'
import { Xmark } from './icons'

// The one bottom-dialog shell for staff surfaces: overlay, content,
// title and description in the token stacking ladder. Widths are the
// Phase 1 container tokens: dialog is the 32rem form sheet, confirm
// the 28rem destructive sheet. Focus behaviour stays Radix's;
// ConfirmDialog passes onOpenAutoFocus to land on Cancel.
//
// The X close button is part of the shell: a bottom sheet on desktop
// has no platform convention to lean on, so the way out is drawn, not
// implied. Form dialogs keep their Cancel beside the actions too.
export function BottomDialog({
  open,
  onOpenChange,
  title,
  description,
  descriptionTone = 'muted',
  width = 'dialog',
  onOpenAutoFocus,
  children,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: ReactNode
  description?: ReactNode
  descriptionTone?: 'muted' | 'body'
  width?: 'dialog' | 'confirm'
  onOpenAutoFocus?: React.ComponentProps<typeof Dialog.Content>['onOpenAutoFocus']
  children: ReactNode
}) {
  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-ink/40 data-[state=open]:animate-fade-in data-[state=closed]:animate-fade-out" />
        <Dialog.Content
          onOpenAutoFocus={onOpenAutoFocus}
          className={[
            'fixed inset-x-0 bottom-0 z-dialog mx-auto max-h-[92dvh] overflow-y-auto overscroll-contain rounded-t-3xl bg-surface p-6 shadow-sheet focus:outline-none data-[state=open]:animate-dialog-in data-[state=closed]:animate-dialog-out',
            width === 'confirm' ? 'max-w-sheet' : 'max-w-dialog',
          ].join(' ')}
        >
          <div className="flex items-start gap-4">
            <div className="min-w-0 flex-1">
              <Dialog.Title className="text-md font-semibold text-ink">{title}</Dialog.Title>
              {description ? (
                <Dialog.Description
                  className={descriptionTone === 'body' ? 'mt-2 text-sub text-body' : 'mt-1 text-sub text-secondary'}
                >
                  {description}
                </Dialog.Description>
              ) : null}
            </div>
            <Dialog.Close asChild>
              <button
                type="button"
                aria-label="Close"
                className="-mr-2 -mt-2 inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-md text-secondary transition-[color,background-color,border-color,opacity,transform] duration-140 hover:text-ink"
              >
                <Xmark />
              </button>
            </Dialog.Close>
          </div>
          {children}
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
