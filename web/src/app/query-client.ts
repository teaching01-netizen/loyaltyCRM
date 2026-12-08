import { QueryClient } from '@tanstack/react-query'
import { ProblemError } from '../shared/api/client'

export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      // A teacher alt-tabs to their slides and back. Refetching the roster on
      // every focus would be a storm for data the stream already keeps current.
      refetchOnWindowFocus: false,
      staleTime: 30_000,
      gcTime: 5 * 60_000,
      retry: (count, error) => {
        if (error instanceof ProblemError && error.problem.status < 500) {
          return false
        }
        return count < 2
      },
    },
    mutations: {
      retry: false,
    },
  },
})
