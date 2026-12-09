import { useId, useRef, type ReactNode } from 'react'
import * as Dialog from '@radix-ui/react-dialog'

// Form primitives. Label above, error below, never a placeholder standing in for
// a label. One file, because four admin forms with four field styles is how a
// product starts to look assembled rather than designed.

export function Field({
  label,
  error,
  helper,
  children,
}: {
  label: string
  error?: string
  helper?: string
  children: (id: string, invalid: boolean) => React.ReactNode
}) {
  const id = useId()
  const invalid = Boolean(error)

  return (
    <div>
      <label htmlFor={id} className="block text-sub font-medium text-ink">
        {label}
      </label>
      <div className="mt-1.5">{children(id, invalid)}</div>
      {error ? (
        <p role="alert" className="mt-1.5 text-sub text-red">
          {error}
        </p>
      ) : helper ? (
        <p className="mt-1.5 text-sub text-muted">{helper}</p>
      ) : null}
    </div>
  )
}

const inputBase =
  'h-10 w-full rounded-md border bg-surface px-3 text-base text-ink outline-none transition-colors duration-140'

export function TextInput({
  id,
  invalid,
  ...rest
}: React.InputHTMLAttributes<HTMLInputElement> & { invalid?: boolean }) {
  return (
    <input
      id={id}
      {...rest}
      className={[inputBase, invalid ? 'border-red' : 'border-line focus:border-tealdeep'].join(' ')}
    />
  )
}

export function TextArea({
  id,
  invalid,
  ...rest
}: React.TextareaHTMLAttributes<HTMLTextAreaElement> & { invalid?: boolean }) {
  return (
    <textarea
      id={id}
      rows={3}
      {...rest}
      className={[
        'w-full rounded-md border bg-surface p-3 text-base text-ink outline-none transition-colors duration-140',
        invalid ? 'border-red' : 'border-line focus:border-tealdeep',
      ].join(' ')}
    />
  )
}

export function Select({
  id,
  invalid,
  children,
  ...rest
}: React.SelectHTMLAttributes<HTMLSelectElement> & { invalid?: boolean }) {
  return (
    <select
      id={id}
      {...rest}
      className={[inputBase, invalid ? 'border-red' : 'border-line focus:border-tealdeep'].join(' ')}
    >
      {children}
    </select>
  )
}

// Checkbox is a row: the box, then the label beside it.
export function Checkbox({
  label,
  checked,
  onChange,
  description,
}: {
  label: string
  checked: boolean
  onChange: (next: boolean) => void
  description?: string
}) {
  return (
    <label className="flex items-start gap-2.5">
      <input
        type="checkbox"
        checked={checked}
        onChange={(event) => onChange(event.target.checked)}
        className="mt-0.5 h-5 w-5 shrink-0 accent-tealdeep"
      />
      <span>
        <span className="block text-base text-ink">{label}</span>
        {description ? <span className="block text-sub text-muted">{description}</span> : null}
      </span>
    </label>
  )
}

// FormActions keeps the primary on the leading edge of the pair, in the same
// order everywhere: the decision, then the way out.
export function FormActions({
  submitLabel,
  busy,
  onCancel,
  disabled,
}: {
  submitLabel: string
  busy?: boolean
  onCancel: () => void
  disabled?: boolean
}) {
  return (
    <div className="flex items-center gap-3 pt-2">
      <button
        type="submit"
        disabled={busy || disabled}
        className="h-10 rounded-md bg-tealdeep px-4 text-base font-medium text-surface transition-transform duration-140 ease-spring disabled:opacity-60"
      >
        {busy ? 'Saving' : submitLabel}
      </button>
      <button type="button" onClick={onCancel} className="h-10 rounded-md px-4 text-base text-muted">
        Cancel
      </button>
    </div>
  )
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
  busy = false,
  error = null,
  onConfirm,
  onClose,
}: {
  open: boolean
  title: string
  description: ReactNode
  confirmLabel?: string
  busy?: boolean
  error?: string | null
  onConfirm: () => void
  onClose: () => void
}) {
  const cancelRef = useRef<HTMLButtonElement>(null)
  return (
    <Dialog.Root
      open={open}
      onOpenChange={(next) => {
        if (!next && !busy) {
          onClose()
        }
      }}
    >
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-30 bg-ink/40" />
        <Dialog.Content
          className="fixed inset-x-0 bottom-0 z-40 mx-auto max-w-[28rem] rounded-t-xl bg-surface p-6 shadow-lg"
          // Focus lands on Cancel, not the destructive commit: an Enter
          // pressed a beat too soon must never be the confirmation.
          onOpenAutoFocus={(event) => {
            event.preventDefault()
            cancelRef.current?.focus()
          }}
        >
          <Dialog.Title className="text-md font-semibold text-ink">{title}</Dialog.Title>
          <Dialog.Description className="mt-2 text-sub text-body">{description}</Dialog.Description>
          {error ? (
            <p role="alert" className="mt-4 text-sub text-red">
              {error}
            </p>
          ) : null}
          <div className="mt-6 flex items-center gap-3">
            <button
              type="button"
              onClick={onConfirm}
              disabled={busy}
              className="h-10 flex-1 rounded-md bg-red text-base font-medium text-surface disabled:opacity-60"
            >
              {busy ? 'Working…' : confirmLabel}
            </button>
            <button
              ref={cancelRef}
              type="button"
              onClick={onClose}
              disabled={busy}
              className="h-10 rounded-md px-4 text-base text-muted disabled:opacity-60"
            >
              Cancel
            </button>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}

// FormError is the one place a whole-form failure appears, above the actions.
export function FormError({ message }: { message: string | null }) {
  if (!message) {
    return null
  }
  return (
    <p role="alert" className="text-sub text-red">
      {message}
    </p>
  )
}
