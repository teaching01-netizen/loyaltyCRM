import { useEffect, useId, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { useMutation } from '@tanstack/react-query'
import { ProblemError } from '../api/client'
import { Button } from './button'
import { ConfirmDialog, DialogClose } from './dialog'
export { ConfirmDialog } from './dialog'
import { Search as SearchIcon, Xmark } from './icons'
import { useDebouncedValue } from '../use-debounced'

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
  useEffect(() => {
    const control = document.getElementById(id)
    if (!control) return
    if (invalid) control.setAttribute('aria-invalid', 'true')
    else control.removeAttribute('aria-invalid')
    if (error || helper) control.setAttribute('aria-describedby', id + '-hint')
    else control.removeAttribute('aria-describedby')
  }, [id, invalid, error, helper])

  return (
    <div>
      <label htmlFor={id} className="block text-sub font-medium text-ink">
        {label}
      </label>
      <div className="mt-1.5">{children(id, invalid)}</div>
      {error ? (
        <p id={id + '-hint'} role="alert" className="mt-1.5 text-sub text-red">
          {error}
        </p>
      ) : helper ? (
        <p id={id + '-hint'} className="mt-1.5 text-sub text-secondary">{helper}</p>
      ) : null}
    </div>
  )
}

// Focus ring unified with the pocket field: a 2px tealdeep ring replaces
// the soft ring the student field shipped, so focus is visible at 3:1+
const inputBase =
  'h-11 md:h-[34px] w-full rounded-md border bg-surface px-3 text-base text-ink outline-none transition-[border-color,box-shadow] duration-140'

const validRing = 'focus:border-tealdeep focus:ring-2 focus:ring-tealdeep'
const invalidRing = 'focus:border-red focus:ring-2 focus:ring-red'

export function TextInput({
  id,
  invalid,
  className = '',
  leading,
  trailing,
  ...rest
}: React.ComponentPropsWithRef<'input'> & {
  invalid?: boolean
  leading?: ReactNode
  trailing?: ReactNode
}) {
  const input = (
    <input
      id={id}
      {...rest}
      className={[
        inputBase,
        invalid ? 'border-red ' + invalidRing : 'border-line ' + validRing,
        leading ? 'pl-9' : '',
        trailing ? 'pr-12 md:pr-9' : '',
        className,
      ].join(' ')}
    />
  )
  if (!leading && !trailing) {
    return input
  }
  return (
    <div className="relative">
      {leading ? (
        <span aria-hidden="true" className="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-muted">
          {leading}
        </span>
      ) : null}
      {input}
      {trailing ? (
        <span className="absolute right-1 top-1/2 flex -translate-y-1/2 items-center">{trailing}</span>
      ) : null}
    </div>
  )
}

// SearchField is the toolbar search pattern: a subtle-filled field at
// rest (bg-subtle, borderless) that turns surface + tealdeep ring on
// focus, a leading search glyph and a trailing clear affordance. The
// text state is local, so typing re-renders this field only; the page
// hears about the query through onQueryChange once the shared 300ms
// debounce settles -- the keystroke-stops-at-the-field rule. Label is
// screen-reader-only by default (toolbar rows); visibleLabel renders
// the Field label treatment for form-grid searches (points). External
// resets (a page Clear-the-search button setting the value to empty)
// are adopted without clobbering newer local typing: an emitted value
// round-tripping back through the value prop is recognised via the
// emitted ref and ignored.
export function SearchField({
  inputRef,
  label,
  visibleLabel = false,
  value,
  onQueryChange,
  placeholder,
  className = '',
}: {
  label: string
  inputRef?: React.Ref<HTMLInputElement>
  visibleLabel?: boolean
  value: string
  onQueryChange: (value: string) => void
  placeholder?: string
  className?: string
}) {
  const id = useId()
  const [text, setText] = useState(value)
  const debounced = useDebouncedValue(text, 300)
  const emitted = useRef(value)

  useEffect(() => {
    if (debounced === text && debounced !== emitted.current) {
      emitted.current = debounced
      onQueryChange(debounced)
    }
  }, [debounced, onQueryChange, text])

  useEffect(() => {
    if (value !== emitted.current) {
      emitted.current = value
      setText(value)
    }
  }, [value])

  const field = (
    <TextInput
      id={id}
      ref={inputRef}
      type="search"
      value={text}
      placeholder={placeholder}
      onChange={(event) => setText(event.target.value)}
      onKeyDown={(event) => {
        if (event.key === 'Escape') {
          setText('')
        }
      }}
      leading={<SearchIcon />}
      trailing={
        text ? (
          <button
            type="button"
            aria-label="Clear search"
            onClick={() => setText('')}
            className="inline-flex h-11 w-11 md:h-8 md:w-8 items-center justify-center rounded-md text-muted transition-colors duration-140 hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-tealdeep"
          >
            <Xmark />
          </button>
        ) : undefined
      }
      className={
        'border-transparent bg-subtle! focus:border-tealdeep focus:bg-surface! [&::-webkit-search-cancel-button]:hidden ' +
        className
      }
    />
  )

  return (
    <>
      <label htmlFor={id} className={visibleLabel ? 'block text-sub font-medium text-ink' : 'sr-only'}>
        {label}
      </label>
      {visibleLabel ? <div className="mt-1.5">{field}</div> : field}
    </>
  )
}

export function TextArea({
  id,
  invalid,
  className = '',
  ...rest
}: React.TextareaHTMLAttributes<HTMLTextAreaElement> & { invalid?: boolean }) {
  return (
    <textarea
      id={id}
      rows={3}
      {...rest}
      className={[
        'w-full rounded-md border bg-surface p-3 text-base text-ink outline-none transition-[border-color,box-shadow] duration-140',
        invalid ? 'border-red ' + invalidRing : 'border-line ' + validRing,
        className,
      ].join(' ')}
    />
  )
}

export function Select({
  id,
  invalid,
  className = '',
  children,
  ...rest
}: React.SelectHTMLAttributes<HTMLSelectElement> & { invalid?: boolean }) {
  return (
    <select
      id={id}
      {...rest}
      className={[inputBase, invalid ? 'border-red ' + invalidRing : 'border-line ' + validRing, className].join(' ')}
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
        {description ? <span className="block text-sub text-secondary">{description}</span> : null}
      </span>
    </label>
  )
}

// FormActions keeps the primary on the leading edge of the pair, in the same
// order everywhere: the decision, then the way out.
export function FormActions({
  submitLabel,
  busy,
  disabled,
}: {
  submitLabel: string
  busy?: boolean
  disabled?: boolean
}) {
  return (
    <div className="flex items-center gap-3 pt-2">
      <Button type="submit" pending={busy} pendingLabel="Saving" disabled={disabled}>
        {submitLabel}
      </Button>
      <DialogClose asChild><Button variant="quiet" disabled={busy}>Cancel</Button></DialogClose>
    </div>
  )
}

// useEntityForm is the admin form lifecycle every entity form shares: the
// whole-form error and per-field errors as state, a submit that clears both
// before mutating, and the server's ProblemError fields/detail mapped onto
// them on failure. A form supplies only its field values, body building
// (inside submit) and success follow-up (invalidate, close, navigate);
// the error behaviour — including wiring ConfirmDialog-style failures —
// stops being re-copied per form.
export function useEntityForm<T>(opts: {
  deactivate?: { label: string; consequence: string } | false
  submit: () => Promise<T>
  fallback: string
  onSuccess: (result: T) => void
}) {
  const [error, setError] = useState<string | null>(null)
  const [fields, setFields] = useState<Record<string, string>>({})
  const [review, setReview] = useState(false)
  const form = useRef<Element | null>(null)
  useEffect(() => {
    if (error) form.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  }, [error, fields])
  const mutation = useMutation({
    mutationFn: opts.submit,
    onSuccess: result => {
      // A create can navigate before React commits the sheet's unmount.
      const sheet = form.current?.closest<HTMLElement>('[role="dialog"]')
      if (sheet) delete sheet.dataset.staffDirty
      form.current?.removeAttribute('data-staff-dirty')
      opts.onSuccess(result)
    },
    onError: (err) => {
      if (err instanceof ProblemError) {
        setFields(err.fields)
        setError(err.problem.detail)
        return
      }
      setError(opts.fallback)
    },
  })
  function submit(event: FormEvent) {
    event.preventDefault()
    form.current = event.currentTarget
    setError(null)
    setFields({})
    if (opts.deactivate) setReview(true)
    else mutation.mutate()
  }
  const confirmation = opts.deactivate && <ConfirmDialog open={review}
    title={opts.deactivate.label + '?'} description={opts.deactivate.consequence}
    confirmLabel={opts.deactivate.label} onClose={() => setReview(false)}
    onConfirm={() => { setReview(false); mutation.mutate() }} />
  return { error, fields, submit, pending: mutation.isPending, confirmation }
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
