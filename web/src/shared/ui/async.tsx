import type { ReactNode } from 'react'
import { problemDetail, ProblemError } from '../api/client'
import { Button } from './button'

// The three states a query has, in one module.
//
// Every screen has to say what it is waiting for, what went wrong, and offer the
// same retry. Written nineteen times, the copy drifts and the retry differs by
// one class name. Written once, a teacher reads the same sentence everywhere,
// and the problem's own detail is what the screen shows.
type GateQuery = {
  isPending: boolean
  isError: boolean
  error: unknown
  refetch: () => unknown
}

type GateOptions = {
  // The skeleton the route draws while it waits, when it has its own shape to
  // keep. Without one the gate says what it is loading.
  pending?: ReactNode
  // One extra action beside the retry, such as a way back to the list.
  action?: ReactNode
}

export function queryGate(
  query: GateQuery,
  what: string,
  options: GateOptions = {},
): ReactNode | null {
  if (query.isPending) {
    return options.pending ?? <GatePending what={what} />
  }
  if (query.isError) {
    return <GateFailed query={query} what={what} action={options.action} />
  }
  return null
}

function GatePending({ what }: { what: string }) {
  return (
    <div className="py-10" role="status">
      <p className="text-base text-secondary">Loading {what}</p>
    </div>
  )
}

function GateFailed({
  query,
  what,
  action,
}: {
  query: GateQuery
  what: string
  action?: ReactNode
}) {
  // The backend's sentence is what a person should read; the fallback only
  // covers a failure that never reached the server.
  const detail = problemDetail(query.error, '') || null
  if (query.error instanceof ProblemError && query.error.problem.status === 403) {
    return <div role="alert">{detail || 'You don’t have access to this page.'}{action}</div>
  }
  const fallback = `${sentence(what)} could not load.`

  return (
    <div className="py-10" role="alert">
      <p className="text-base text-ink">{detail ?? fallback}</p>
      <Button size="sm" className="mt-3" onClick={() => void query.refetch()}>
        Try again
      </Button>
      {action}
    </div>
  )
}

// sentence turns "the ledger" into "The ledger", which is how the fallback
// starts. It is one line because the only thing it may not do is shout.
function sentence(what: string): string {
  return what.length === 0 ? what : what[0]?.toUpperCase() + what.slice(1)
}
