import { api } from './client'
import { qk } from './keys'
import type { Me } from './types'

// The signed-in user. The shell reads it for the nav, and any screen that shows
// or hides a section by permission reads the same cached copy.
export const meQuery = {
  queryKey: qk.me(),
  queryFn: () => api<Me>('/auth/me'),
  staleTime: 5 * 60_000,
}
