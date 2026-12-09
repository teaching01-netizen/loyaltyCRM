import { useId } from 'react'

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
