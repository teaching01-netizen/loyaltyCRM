import { focusRingClass } from './button'

// Tier S filter/segment chips (docs/design/09): a border at every
// state, so inactive chips read as controls, not labels. Selected
// adds tealsoft fill + tealdeep border + semibold — shape, colour
// and weight together, never colour alone. Generalises the check-in
// page's segmented ViewTab to every filter row. Tracked single-select
// groups (redemptions status, ledger months, campaign kind) use
// Segmented (segmented.tsx) instead -- one pill track, neutral tile;
// chipClass remains for standalone chips and nav SubTabs. Shares the button
// focus ring and press scale (button.tsx): same primitives, same
// keyboard and pointer feedback.
export function chipClass(active: boolean): string {
  return [
    'inline-flex h-11 md:h-8 items-center rounded-pill border px-3.5 text-sub transition-[color,background-color,border-color,opacity,transform] duration-140 active:scale-[0.98]',
    focusRingClass,
    active
      ? 'border-tealdeep/40 bg-tealsoft font-semibold text-tealdeep'
      : 'border-line bg-surface text-secondary hover:border-muted hover:text-ink',
  ].join(' ')
}