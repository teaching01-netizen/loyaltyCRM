import { QueryClientProvider } from '@tanstack/react-query'
import { RouterProvider } from 'react-router-dom'
import { queryClient } from './query-client'
import { router } from './router'
import { SnackbarViewport } from '../shared/snackbar'

export function Providers() {
  // No MotionConfig at the root any more: the motion library is a lazy
  // route chunk (checkin / bag panels carry their own reducedMotion
  // config), and the entry surfaces (snackbar, BalanceNumber) animate
  // in CSS, which the reduced-motion block in theme.css already governs.
  return (
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
      <SnackbarViewport />
    </QueryClientProvider>
  )
}
