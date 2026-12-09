import type { ReactNode } from 'react'
import * as Dialog from '@radix-ui/react-dialog'
import { motion } from 'motion/react'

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
        <Dialog.Overlay className="fixed inset-0 z-40 bg-ink/40" />
        <Dialog.Content className="fixed inset-x-0 bottom-0 z-50 mx-auto max-w-[26rem] rounded-t-3xl bg-surface p-5 pb-[max(1.25rem,env(safe-area-inset-bottom))] shadow-xl focus:outline-none">
          <Dialog.Title className="sr-only">{title}</Dialog.Title>
          <div aria-hidden="true" className="mx-auto mb-4 h-1 w-9 rounded-full bg-line" />
          <motion.div
            initial={{ y: 32, opacity: 0 }}
            animate={{ y: 0, opacity: 1 }}
            transition={{ type: 'spring', stiffness: 380, damping: 38 }}
          >
            {children}
          </motion.div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
