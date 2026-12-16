import { useRef, useState, type ReactNode } from 'react'
import { Button } from './button'
import { hasDraft } from '../drafts'
import * as Dialog from '@radix-ui/react-dialog'
import { Xmark } from './icons'

// Staff dialogs use a bottom sheet on phones and a centered panel on larger screens.
export function BottomDialog({
  open,
  onOpenChange,
  title,
  description,
  dismissible = true,
  dirty,
  discardMessage,
  descriptionTone = 'muted',
  width = 'dialog',
  onOpenAutoFocus,
  children,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: ReactNode
  description?: ReactNode
  dismissible?: boolean
  dirty?: boolean
  discardMessage?: string
  descriptionTone?: 'muted' | 'body'
  width?: 'dialog' | 'confirm'
  onOpenAutoFocus?: React.ComponentProps<typeof Dialog.Content>['onOpenAutoFocus']
  children: ReactNode
}) {
  const content = useRef<HTMLDivElement>(null)
  const returnFocus = useRef<HTMLElement | null>(null)
  const discard = useDiscard(discardMessage)
  return (
    <Dialog.Root open={open} onOpenChange={next => {
      if (next) return onOpenChange(true)
      if (!dismissible) return
      discard.request(Boolean(content.current && hasDraft(content.current)), () => onOpenChange(false))
    }}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-ink/40 data-[state=open]:animate-fade-in data-[state=closed]:animate-fade-out" />
        <Dialog.Content
          ref={content}
          data-staff-dirty={dirty}
          onChangeCapture={event => {
            const target = event.target as HTMLElement
            if (dirty === undefined && target.closest('[role="dialog"]') === event.currentTarget && !target.matches('[type="search"], [accept=".xlsx"], [autocomplete="one-time-code"]'))
              event.currentTarget.dataset.staffDirty = 'true'
          }}
          onInputCapture={event => {
            if (dirty === undefined && (event.target as HTMLElement).closest('[contenteditable="true"]')?.closest('[role="dialog"]') === event.currentTarget) event.currentTarget.dataset.staffDirty = 'true'
          }}
          onCloseAutoFocus={event => {
            if (returnFocus.current?.isConnected) {
              event.preventDefault()
              returnFocus.current.focus({ preventScroll: true })
            }
          }}
          onOpenAutoFocus={event => {
            returnFocus.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
            if (onOpenAutoFocus) return onOpenAutoFocus(event)
            const field = content.current?.querySelector<HTMLElement>('input:not([type="hidden"],[type="file"],:disabled), textarea:enabled, select:enabled, [contenteditable="true"]')
            if (field) { event.preventDefault(); field.focus() }
          }}
          className={[
            'staff-dialog fixed inset-x-0 bottom-0 z-dialog mx-auto max-h-[92dvh] overflow-y-auto overscroll-contain rounded-t-3xl bg-surface p-6 shadow-sheet focus:outline-none data-[state=open]:animate-dialog-in data-[state=closed]:animate-dialog-out',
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
            {dismissible && <Dialog.Close asChild>
              <button
                type="button"
                aria-label="Close"
                className="-mr-2 -mt-2 inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-md text-secondary transition-[color,background-color,border-color,opacity,transform] duration-140 hover:text-ink"
              >
                <Xmark />
              </button>
            </Dialog.Close>}
          </div>
          {children}
          {discard.dialog}
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}

export const DialogClose = Dialog.Close

// Keep the requested action with its owner. Cancel, Escape and outside clicks
// clear it without unmounting the editor or retaining a stale callback.
export function useDiscard(description = 'Your unsaved changes will be lost.') {
  const [action, setAction] = useState<(() => void) | null>(null)
  function request(dirty: boolean, proceed: () => void) {
    if (dirty) setAction(() => proceed)
    else proceed()
  }
  const dialog = action && <ConfirmDialog open title="Discard unsaved changes?"
    description={description} confirmLabel="Discard changes"
    onClose={() => setAction(null)}
    onConfirm={() => { setAction(null); action() }} />
  return { request, dialog }
}

// ConfirmDialog is the one confirmation shape for destructive staff
// actions (terminate, archive, remove, deactivate, end class): the
// consequence in words first, one red commit, Cancel beside it. The
// optional error keeps the dialog open on failure so the person reads
// why nothing happened instead of a vanished click.
export function ConfirmDialog({
  open,
  title,
  description,
  confirmLabel = 'Confirm',
  confirmDisabled = false,
  variant = 'danger',
  busy = false,
  error = null,
  onConfirm,
  onClose,
}: {
  open: boolean
  title: string
  description: ReactNode
  confirmLabel?: string
  confirmDisabled?: boolean
  variant?: 'primary' | 'danger'
  busy?: boolean
  error?: string | null
  onConfirm: () => void
  onClose: () => void
}) {
  const cancelRef = useRef<HTMLButtonElement>(null)
  return (
    <BottomDialog
      open={open}
      dismissible={!busy}
      onOpenChange={(next) => {
        if (!next && !busy) {
          onClose()
        }
      }}
      title={title}
      description={description}
      descriptionTone="body"
      width="confirm"
      // Focus lands on Cancel, not the destructive commit: an Enter
      // pressed a beat too soon must never be the confirmation.
      onOpenAutoFocus={(event) => {
        event.preventDefault()
        cancelRef.current?.focus()
      }}
    >
      {error ? (
        <p role="alert" className="mt-4 text-sub text-red">
          {error}
        </p>
      ) : null}
      <div className="mt-6 flex items-center gap-3">
        <Button variant={variant} className="flex-1" disabled={confirmDisabled} pending={busy} pendingLabel="Working…" onClick={onConfirm}>
          {confirmLabel}
        </Button>
        <Button ref={cancelRef} variant="quiet" disabled={busy} onClick={onClose}>
          Cancel
        </Button>
      </div>
    </BottomDialog>
  )
}
