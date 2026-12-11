import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { render } from '@testing-library/react'
import type { ReactNode } from 'react'
import { StudentPocketProvider, type PocketKind } from '../shared/student-data'
import { SnackbarViewport } from '../shared/snackbar'

// The one pocket test harness: fresh QueryClient (no retries), a memory
// router, and the pocket provider mounted with a Capability kind — the same
// mount production uses, so tests cross the provider seam instead of
// re-assembling the surface per file.
export function pocketClient() {
  return new QueryClient({ defaultOptions: { queries: { retry: false } } })
}

export function pocketWrapper(client: QueryClient, kind: PocketKind) {
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <StudentPocketProvider kind={kind}>{children}</StudentPocketProvider>
      </MemoryRouter>
    </QueryClientProvider>
  )
}

export function mountPocket({
  kind,
  route = '/student',
  children,
}: {
  kind: PocketKind
  route?: string
  children: ReactNode
}) {
  const client = pocketClient()
  const utils = render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[route]}>
        <StudentPocketProvider kind={kind}>
          {children}
        </StudentPocketProvider>
        <SnackbarViewport />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return { client, ...utils }
}
