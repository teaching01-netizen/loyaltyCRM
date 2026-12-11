import { focusRingClass } from './button'

// Tier S tracked groups (docs/design/09, amended 2026-12-10): one pill
// track with a neutral selected tile, generalising the check-in
// page's ViewTab pattern to desk filter rows. Selected = surface fill
// + shadow-control + semibold ink — fill and weight carry the state,
// hue does not (blue stays pressable/live only). Segments keep the
// chip heights (44px touch below md, h-8 desk), so no hit area shrinks;
// the track adds p-1 around them. Standalone chips and nav SubTabs
// keep chipClass (chip.ts). Visual only: same buttons + aria-pressed
// semantics as the chips it replaces; no sliding indicator, no JS
// measuring -- the tile swaps on the shared 140ms transition.
export const segmentedTrackClass =
  'inline-flex flex-wrap items-center gap-1 rounded-pill border border-line bg-subtle p-1'

export function segmentClass(active: boolean): string {
  return [
    'inline-flex h-11 md:h-8 items-center justify-center rounded-pill px-3.5 text-sub transition-[color,background-color,opacity,transform] duration-140 active:scale-[0.98]',
    focusRingClass,
    active
      ? 'bg-surface font-semibold text-ink shadow-control'
      : 'text-secondary hover:text-ink',
  ].join(' ')
}

export function Segmented<T extends string>({
  label,
  value,
  options,
  onChange,
  className = '',
}: {
  label: string
  value: T
  options: Array<{ value: T; label: string }>
  onChange: (value: T) => void
  className?: string
}) {
  return (
    <div
      role="group"
      aria-label={label}
      className={[segmentedTrackClass, className].join(' ')}
    >
      {options.map((option) => {
        const active = option.value === value
        return (
          <button
            key={option.value === '' ? '__empty' : option.value}
            type="button"
            aria-pressed={active}
            onClick={() => onChange(option.value)}
            className={segmentClass(active)}
          >
            {option.label}
          </button>
        )
      })}
    </div>
  )
}