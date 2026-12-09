import { useState } from 'react'
import {
  type InfiniteData,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import * as Dialog from '@radix-ui/react-dialog'
import { api, post, ProblemError } from '../shared/api/client'
import { meQuery } from '../shared/api/me'
import { qk } from '../shared/api/keys'
import type {
  BulkFailure,
  BulkOutcome,
  Redemption,
  RedemptionsPage,
  RedemptionStatus,
} from '../shared/api/types'
import { formatAge, plural } from '../shared/format'
import { RewardsSubnav } from './rewards'
import { queryGate } from '../shared/ui/async'

const FILTERS: { value: RedemptionStatus; label: string }[] = [
  { value: 'awaiting', label: 'Awaiting' },
  { value: 'delivered', label: 'Delivered' },
  { value: 'rejected', label: 'Rejected' },
]

// The design asks for four characters; the server's own floor is three.
const MIN_REASON = 4

const PAGE_SIZE = 50

type BulkResult = { done: string[]; failed: BulkFailure[] }
type BulkJob = {
  ids: number[]
  verb: 'delivered' | 'rejected'
  run: (ids: number[]) => Promise<BulkResult>
}

// The fulfilment queue. It is worked from the front: oldest first, with the age
// in every row, because age is the one number that decides what comes next.
export function RedemptionsRoute() {
  const queryClient = useQueryClient()
  const me = useQuery(meQuery)
  const canRedeem = me.data?.permissions.includes('redemption') ?? false

  const [status, setStatus] = useState<RedemptionStatus>('awaiting')
  const [query, setQuery] = useState('')
  const [selected, setSelected] = useState<Set<number>>(new Set())
  const [failures, setFailures] = useState<Record<number, string>>({})
  const [notice, setNotice] = useState<string | null>(null)
  const [rejectOpen, setRejectOpen] = useState(false)

  const key = qk.redemptions(status, query)

  const queue = useInfiniteQuery({
    queryKey: key,
    queryFn: ({ pageParam }) =>
      api<RedemptionsPage>(
        `/redemptions?status=${status}&q=${encodeURIComponent(query)}&limit=${PAGE_SIZE}` +
          (pageParam ? `&after=${pageParam}` : ''),
      ),
    initialPageParam: undefined as number | undefined,
    // The server returns a cursor for any non-empty page, so a short page is the
    // last one. Without this the header claims "2+" and offers a Load more that
    // returns nothing.
    getNextPageParam: (last) =>
      last.redemptions.length < PAGE_SIZE ? undefined : (last.next_cursor ?? undefined),
  })


  // Optimistic for the bulk action only, with a revert on a whole-request
  // failure. Rows that the server refuses come back on the refetch, with the
  // reason under them and their selection kept.
  const bulk = useMutation({
    mutationFn: (job: BulkJob) => job.run(job.ids),
    onMutate: async (job) => {
      await queryClient.cancelQueries({ queryKey: key })
      const snapshot = queryClient.getQueryData<InfiniteData<RedemptionsPage>>(key)
      queryClient.setQueryData<InfiniteData<RedemptionsPage>>(key, (old) => without(old, job.ids))
      return { snapshot }
    },
    onError: (error, _job, context) => {
      queryClient.setQueryData(key, context?.snapshot)
      setNotice(error instanceof ProblemError ? error.problem.detail : 'Nothing changed. Try again.')
    },
    onSuccess: (result, job) => {
      setFailures(Object.fromEntries(result.failed.map((f) => [Number(f.id), f.detail])))
      setSelected(new Set(result.failed.map((f) => Number(f.id))))
      setNotice(summary(result, job.verb))
    },
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: ['redemptions'] })
    },
  })

  const rows = queue.data?.pages.flatMap((page) => page.redemptions) ?? []
  const awaiting = status === 'awaiting'
  const ids = [...selected]
  // "+" only while more pages exist; a short final page makes the count exact.
  const countLabel = queue.hasNextPage ? `${rows.length}+` : `${rows.length}`

  function chooseStatus(next: RedemptionStatus) {
    setStatus(next)
    setSelected(new Set())
    setFailures({})
    setNotice(null)
  }

  function toggle(id: number) {
    setSelected((prev) => {
      const next = new Set(prev)
      if (next.has(id)) {
        next.delete(id)
      } else {
        next.add(id)
      }
      return next
    })
  }

  function toggleAll() {
    setSelected((prev) =>
      prev.size === rows.length && rows.length > 0 ? new Set() : new Set(rows.map((r) => r.redemption_id)),
    )
  }

  function deliver() {
    setNotice(null)
    setFailures({})
    bulk.mutate({
      ids,
      verb: 'delivered',
      run: async (list) => {
        const outcome = await post<BulkOutcome>('/redemptions/deliver', { redemption_ids: list })
        return { done: outcome.delivered, failed: outcome.failed }
      },
    })
  }

  function reject(reason: string) {
    setRejectOpen(false)
    setNotice(null)
    setFailures({})
    bulk.mutate({ ids, verb: 'rejected', run: (list) => rejectEach(list, reason) })
  }

  return (
    <section>
      <RewardsSubnav current="redemptions" canRedeem={canRedeem} />

      <h1 className="mt-6 text-xl">Redemptions</h1>
      <p className="mt-1 text-sub text-muted">
        {queue.data
          ? awaiting
            ? `${countLabel} ${plural(rows.length, 'redemption')} waiting, oldest first`
            : `${countLabel} ${statusLabel(status).toLowerCase()}`
          : 'Loading redemptions'}
      </p>

      <div className="mt-6 flex flex-wrap items-center gap-3">
        <div role="group" aria-label="Filter by status" className="flex items-center gap-1">
          {FILTERS.map((filter) => (
            <button
              key={filter.value}
              type="button"
              aria-pressed={status === filter.value}
              onClick={() => chooseStatus(filter.value)}
              className={[
                'inline-flex h-8 items-center rounded-md px-3 text-sub transition-colors duration-140',
                status === filter.value ? 'bg-tealsoft text-tealdeep' : 'text-muted hover:text-ink',
              ].join(' ')}
            >
              {filter.label}
            </button>
          ))}
        </div>

        <label className="ml-auto block">
          <span className="sr-only">Search redemptions</span>
          <input
            type="search"
            placeholder="Name or W-code"
            value={query}
            onChange={(event) => {
              setQuery(event.target.value)
              setSelected(new Set())
            }}
            className="h-9 w-full max-w-[16rem] rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep"
          />
        </label>
      </div>

      {notice ? (
        <p role="status" className="mt-4 text-sub text-ink">
          {notice}
        </p>
      ) : null}

      <div className="mt-4 border-t border-line">
        {queryGate(queue, 'redemptions', { pending: <SkeletonRows /> })}

        {queue.data && rows.length === 0 ? (
          <div className="py-10">
            {query ? (
              <>
                <p className="text-base text-ink">No redemption matches “{query}”.</p>
                <button type="button" onClick={() => setQuery('')} className="mt-2 text-sub text-tealdeep">
                  Clear the search
                </button>
              </>
            ) : (
              <p className="text-base text-ink">
                {awaiting ? 'Nothing waiting to be delivered' : `No ${statusLabel(status).toLowerCase()} redemptions`}
              </p>
            )}
          </div>
        ) : null}

        {rows.length > 0 ? (
          <>
            {awaiting ? (
              <label className="flex items-center gap-3 border-b border-line py-2.5 text-sub text-muted">
                <input
                  type="checkbox"
                  checked={selected.size > 0 && selected.size === rows.length}
                  onChange={toggleAll}
                  aria-label="Select all loaded redemptions"
                  className="h-5 w-5 accent-tealdeep"
                />
                Select all
              </label>
            ) : null}

            <ul>
              {rows.map((row) => (
                <QueueRow
                  key={row.redemption_id}
                  row={row}
                  awaiting={awaiting}
                  checked={selected.has(row.redemption_id)}
                  failure={failures[row.redemption_id]}
                  onToggle={() => toggle(row.redemption_id)}
                />
              ))}
            </ul>
          </>
        ) : null}

        {queue.hasNextPage ? (
          <div className="py-4">
            <button
              type="button"
              onClick={() => queue.fetchNextPage()}
              disabled={queue.isFetchingNextPage}
              className="text-sub text-tealdeep disabled:opacity-60"
            >
              {queue.isFetchingNextPage ? 'Loading more' : 'Load more'}
            </button>
          </div>
        ) : null}
      </div>

      {awaiting && selected.size > 0 ? (
        <BulkBar
          count={selected.size}
          busy={bulk.isPending}
          onDeliver={deliver}
          onReject={() => setRejectOpen(true)}
          onClear={() => setSelected(new Set())}
        />
      ) : null}

      <RejectSheet
        open={rejectOpen}
        onOpenChange={setRejectOpen}
        count={selected.size}
        busy={bulk.isPending}
        onConfirm={reject}
      />
    </section>
  )
}

function QueueRow({
  row,
  awaiting,
  checked,
  failure,
  onToggle,
}: {
  row: Redemption
  awaiting: boolean
  checked: boolean
  failure: string | undefined
  onToggle: () => void
}) {
  return (
    <li className="flex items-start gap-3 border-b border-line py-3">
      {awaiting ? (
        <input
          type="checkbox"
          checked={checked}
          onChange={onToggle}
          aria-label={`Select ${row.student.full_name}`}
          className="mt-0.5 h-5 w-5 shrink-0 accent-tealdeep"
        />
      ) : null}

      <div className="min-w-0 flex-1">
        <p className="text-base text-ink">
          <span className="font-medium">{row.student.full_name}</span>{' '}
          <span className="num text-sub text-muted">{row.student.wcode}</span>
        </p>
        <p className="mt-0.5 text-sub text-muted">
          {row.reward.name} · <span className="num">{row.points}</span> points
        </p>
        {row.reason ? <p className="mt-0.5 text-sub text-muted">{row.reason}</p> : null}
        {failure ? (
          <p role="alert" className="mt-1 text-sub text-red">
            {failure}
          </p>
        ) : null}
      </div>

      <p className="shrink-0 pt-0.5 text-sub text-muted">
        {awaiting ? formatAge(row.age_hours) : statusLabel(row.status)}
      </p>
    </li>
  )
}

// BulkBar appears on selection and carries the only two actions. Deliver is the
// primary ink; Reject is a quiet red text button, never a red fill.
function BulkBar({
  count,
  busy,
  onDeliver,
  onReject,
  onClear,
}: {
  count: number
  busy: boolean
  onDeliver: () => void
  onReject: () => void
  onClear: () => void
}) {
  return (
    <div className="sticky bottom-6 mt-6 flex items-center gap-4 rounded-xl border border-line bg-surface/80 px-4 py-3 shadow-lg backdrop-blur-xl backdrop-saturate-150">
      <p className="text-sub text-ink">
        <span className="num">{count}</span> selected
      </p>
      <div className="flex-1" />
      <button type="button" onClick={onClear} disabled={busy} className="text-sub text-muted disabled:opacity-60">
        Clear
      </button>
      <button
        type="button"
        onClick={onReject}
        disabled={busy}
        className="h-9 rounded-md px-3 text-sub font-medium text-red disabled:opacity-60"
      >
        Reject
      </button>
      <button
        type="button"
        onClick={onDeliver}
        disabled={busy}
        className="h-9 rounded-md bg-tealdeep px-4 text-sub font-medium text-surface disabled:opacity-60"
      >
        Deliver
      </button>
    </div>
  )
}

// RejectSheet takes the reason before anything is sent. The data model refuses a
// rejection without one, so a bare confirm would only fail on the server.
function RejectSheet({
  open,
  onOpenChange,
  count,
  busy,
  onConfirm,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  count: number
  busy: boolean
  onConfirm: (reason: string) => void
}) {
  const [reason, setReason] = useState('')
  const trimmed = reason.trim()
  const ready = trimmed.length >= MIN_REASON

  return (
    <Dialog.Root
      open={open}
      onOpenChange={(next) => {
        onOpenChange(next)
        if (!next) {
          setReason('')
        }
      }}
    >
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-30 bg-ink/40" />
        <Dialog.Content className="fixed inset-x-0 bottom-0 z-40 mx-auto max-w-[32rem] rounded-t-xl bg-surface p-6 shadow-lg">
          <Dialog.Title className="text-md font-semibold text-ink">
            Reject {count} {plural(count, 'redemption')}
          </Dialog.Title>
          <Dialog.Description className="mt-1 text-sub text-muted">
            Each redemption keeps this reason on its record.
          </Dialog.Description>

          <label htmlFor="reject-reason" className="mt-6 block text-sub font-medium text-ink">
            Reason
          </label>
          <textarea
            id="reject-reason"
            rows={3}
            value={reason}
            onChange={(event) => setReason(event.target.value)}
            className="mt-2 w-full rounded-md border border-line bg-surface p-3 text-base text-ink outline-none focus:border-tealdeep"
          />
          <p className="mt-2 text-sub text-muted">At least {MIN_REASON} characters</p>

          <div className="mt-8 flex items-center gap-3">
            <button
              type="button"
              disabled={!ready || busy}
              onClick={() => {
                onConfirm(trimmed)
                setReason('')
              }}
              className="h-10 rounded-md px-4 text-base font-medium text-red disabled:opacity-60"
            >
              {busy ? 'Rejecting' : 'Reject'}
            </button>
            <Dialog.Close className="h-10 rounded-md px-4 text-base text-muted">Cancel</Dialog.Close>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}

function SkeletonRows() {
  return (
    <ul aria-hidden="true">
      {[0, 1, 2, 3, 4].map((i) => (
        <li key={i} className="flex items-center gap-3 border-b border-line py-3">
          <div className="h-5 w-5 rounded-sm bg-subtle" />
          <div className="flex-1">
            <div className="h-4 w-1/3 rounded-sm bg-subtle" />
            <div className="mt-2 h-3 w-1/2 rounded-sm bg-subtle" />
          </div>
        </li>
      ))}
    </ul>
  )
}

// rejectEach runs one reject per row. The endpoint takes one id at a time, so a
// partial result is the normal case and is reported row by row.
async function rejectEach(ids: number[], reason: string): Promise<BulkResult> {
  const settled = await Promise.allSettled(ids.map((id) => post(`/redemptions/${id}/reject`, { reason })))
  const result: BulkResult = { done: [], failed: [] }
  ids.forEach((id, i) => {
    const outcome = settled[i]
    if (!outcome) {
      return
    }
    if (outcome.status === 'fulfilled') {
      result.done.push(String(id))
    } else {
      result.failed.push(failureOf(id, outcome.reason))
    }
  })
  return result
}

function failureOf(id: number, error: unknown): BulkFailure {
  if (error instanceof ProblemError) {
    return { id: String(id), code: error.code, detail: error.problem.detail }
  }
  return { id: String(id), code: 'INTERNAL', detail: 'That could not be changed. Try again.' }
}

function without(old: InfiniteData<RedemptionsPage> | undefined, ids: number[]) {
  if (!old) {
    return old
  }
  const gone = new Set(ids)
  return {
    ...old,
    pages: old.pages.map((page) => ({
      ...page,
      redemptions: page.redemptions.filter((row) => !gone.has(row.redemption_id)),
    })),
  }
}

// summary is the sentence a bulk action ends on: "18 delivered, 2 failed".
function summary(result: BulkResult, verb: string): string {
  const done = `${result.done.length} ${verb}`
  return result.failed.length === 0 ? done : `${done}, ${result.failed.length} failed`
}

function statusLabel(status: RedemptionStatus): string {
  switch (status) {
    case 'awaiting':
      return 'Awaiting'
    case 'delivered':
      return 'Delivered'
    case 'rejected':
      return 'Rejected'
    case 'cancelled':
      return 'Cancelled'
  }
}
