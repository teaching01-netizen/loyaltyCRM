import { forwardRef, type ButtonHTMLAttributes } from 'react'

// The staff button, once. Before this primitive the same teal class
// string was copied fifteen-plus times with drifting heights (h-9,
// h-10, h-11) and disabled opacities (40/45/60). Sizes map to those
// three heights; sm is the toolbar size, md the form size, lg the
// room's one loud action. Quiet is the text-only way out of a form.
// Pending swaps the label, matching the staff busy-text pattern; the
// pocket keeps its own spinner button (student.tsx PrimaryButton).
//
// Affordance tiers (docs/design/09): primary/danger filled = Tier A;
// secondary bordered = Tier B (toolbar + row actions, size xs);
// dangerQuiet bordered red = Tier C (quiet destructive — shape plus
// colour, never a bare red word, which reads as an error label);
// quiet muted text = ONLY inside dialogs beside a filled commit
// (Cancel/Keep), never standalone, where it reads as disabled.
export type ButtonVariant = 'primary' | 'danger' | 'dangerQuiet' | 'secondary' | 'quiet'
export type ButtonSize = 'xs' | 'sm' | 'md' | 'lg'

export type ButtonProps = ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: ButtonVariant
  size?: ButtonSize
  pending?: boolean
  pendingLabel?: string
}

// Heights are breakpoint-based: 44px touch targets below md, desk
// density at md and up (owner decision, docs/design/08). xs is the
// row-action size: 44px touch, h-8 desk, tighter padding so four
// actions fit a dense row.
const sizeClass: Record<ButtonSize, string> = {
  xs: 'h-11 md:h-8 px-2.5 text-sub',
  sm: 'h-11 md:h-[34px] px-4 text-sub',
  md: 'h-11 md:h-[34px] px-4 text-base',
  lg: 'h-11 px-5 text-base',
}

// The one keyboard focus ring for shared controls (buttons, chips).
// Inputs and the pocket primary button already ring tealdeep; this
// extends the same treatment to the staff button/chip primitives, which
// previously had none. Press feedback is active:scale in buttonClass:
// a 2% shrink on the existing transform transition (pointer-down,
// 140ms ease-spring) -- compositor-only, no layout cost.
export const focusRingClass =
  'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-tealdeep'

const variantClass: Record<ButtonVariant, string> = {
  primary: 'bg-tealdeep font-medium text-surface hover:bg-tealdark',
  danger: 'bg-red font-medium text-surface hover:bg-red/90',
  dangerQuiet: 'border border-red/50 font-medium text-red hover:bg-redsoft',
  secondary: 'border border-line bg-surface font-medium text-ink hover:border-muted',
  quiet: 'text-muted hover:text-ink',
}

// buttonClass is the same styling as a class string, for actions that
// are links (<Link>/<a>) but should read as buttons — e.g. the room
// header's Absences toolbar link.
export function buttonClass({
  variant = 'secondary',
  size = 'md',
  className = '',
}: {
  variant?: ButtonVariant
  size?: ButtonSize
  className?: string
} = {}): string {
  return [
    'inline-flex select-none items-center justify-center gap-2 rounded-md transition-[background-color,transform,opacity] duration-140 ease-spring active:scale-[0.98] disabled:cursor-not-allowed disabled:opacity-60',
    focusRingClass,
    variantClass[variant],
    sizeClass[size],
    className,
  ].join(' ')
}

export const Button = forwardRef<HTMLButtonElement, ButtonProps>(function Button(
  { variant = 'primary', size = 'md', pending = false, pendingLabel, disabled, children, type = 'button', className = '', ...rest },
  ref,
) {
  return (
    <button
      ref={ref}
      type={type}
      disabled={disabled || pending}
      aria-busy={pending || undefined}
      className={buttonClass({ variant, size, className })}
      {...rest}
    >
      {pending ? (
        <span aria-hidden="true" data-testid="button-spinner" className="h-3.5 w-3.5 shrink-0 animate-spin rounded-full border-2 border-current border-t-transparent" />
      ) : null}
      {/* Label swap without layout shift: both labels share one grid
          cell, so the button stays as wide as the wider label and the
          Cancel beside it never jumps when Saving starts. The hidden
          label is visibility:hidden, so the accessible name is the
          visible one. */}
      <span className="grid">
        <span className={['col-start-1 row-start-1', pending && pendingLabel ? 'invisible' : ''].join(' ')}>{children}</span>
        {pendingLabel ? (
          <span className={['col-start-1 row-start-1', pending ? '' : 'invisible'].join(' ')}>{pendingLabel}</span>
        ) : null}
      </span>
    </button>
  )
})
