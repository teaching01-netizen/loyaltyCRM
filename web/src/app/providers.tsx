import { QueryClientProvider } from '@tanstack/react-query'
import { RouterProvider } from 'react-router-dom'
import { MotionConfig } from 'motion/react'
import { queryClient } from './query-client'
import { router } from './router'
import { SnackbarViewport } from '../shared/snackbar'

export function Providers() {
  return (
    <MotionConfig reducedMotion="user">
      <QueryClientProvider client={queryClient}>
        <RouterProvider router={router} />
        <SnackbarViewport />
      </QueryClientProvider>
    </MotionConfig>
  )
}
