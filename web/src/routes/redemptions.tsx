import { useFilter } from '../shared/use-filter'
import { useEffect, useRef, useState } from 'react'
import {
  type InfiniteData,
  keepPreviousData,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { textLinkClass } from '../shared/ui/link'
import * as Dialog from '@radix-ui/react-dialog'
import { ProblemError } from '../shared/api/client'
import { deliverRedemptions, listRedemptions, listRewards, rejectRedemption } from '../shared/api/ops/rewards'
import { meQuery } from '../shared/api/ops/session'
import { qk } from '../shared/api/keys'
import type { BulkFailure, Redemption, RedemptionsPage, RedemptionStatus } from '../shared/api/types'
import { formatAge, formatDateTime, plural } from '../shared/format'
import { RewardsSubnav } from './rewards'
import { queryGate } from '../shared/ui/async'
import { Button } from '../shared/ui/button'
import { Segmented } from '../shared/ui/segmented'
import { ExportLink } from '../shared/ui/link'
import { BottomDialog } from '../shared/ui/dialog'
import { ConfirmDialog, Field, SearchField, Select, TextInput } from '../shared/ui/form'
import { newOperationId } from '../shared/operation-id'

const FILTERS: { value: RedemptionStatus; label: string }[] = [
  { value: 'awaiting', label: 'Awaiting' },
  { value: 'delivered', label: 'Delivered' },
  { value: 'rejected', label: 'Rejected' },
]

// The design asks for four characters; the server's own floor is three.
const MIN_REASON = 4

const PAGE_SIZE = 50

// S13: a whole-request failure leaves the outcome unknown — some rows may
// already be committed beside the ones that were not. Never claim nothing
// changed; reload the queue and confirm each row before handing over again.
const UNKNOWN_OUTCOME =
  'Delivery outcome unknown. Reloading the queue — confirm each row before handing over again.'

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

  const [status, setStatus] = useFilter<RedemptionStatus>('status', 'awaiting', FILTERS.map(f => f.value))
  const [query, setQuery] = useFilter('query')
  const [rewardId, setRewardId] = useFilter('rewardId')
  const [from, setFrom] = useFilter('from')
  const [to, setTo] = useFilter('to')
  const [selected, setSelected] = useState<Set<number>>(new Set())
  const [failures, setFailures] = useState<Record<number, string>>({})
  const [notice, setNotice] = useState<string | null>(null)
  const [rejectOpen, setRejectOpen] = useState(false)
  const [deliverOpen, setDeliverOpen] = useState(false)

  // Reset only after navigation commits. A cancelled filter or history
  // transition must retain both the selection and the rejection note.
  useEffect(() => {
    setSelected(new Set())
    setRejectOpen(false)
    setDeliverOpen(false)
    setFailures({})
    setNotice(null)
  }, [status, query, rewardId, from, to])

  const canListRewards = me.data?.permissions.includes('reward') ?? false
  const rewards = useQuery({
    enabled: canListRewards,
    queryKey: qk.rewards(''),
    queryFn: () => listRewards(''),
  })

  // qk.redemptions carries only status+q, so the reward/date filters ride
  // along in a local key with the same prefix (bulk invalidation still hits).
  const key = ['redemptions', { status, q: query, reward_id: rewardId, from, to }] as const

  const queue = useInfiniteQuery({
    queryKey: key,
    queryFn: ({ pageParam }) =>
      listRedemptions(status, query, PAGE_SIZE, pageParam, { rewardId, from, to }),
    initialPageParam: undefined as number | undefined,
    // The server returns a cursor for any non-empty page, so a short page is the
    // last one. Without this the header claims "2+" and offers a Load more that
    // returns nothing.
    getNextPageParam: (last) =>
      last.redemptions.length < PAGE_SIZE ? undefined : (last.next_cursor ?? undefined),
    placeholderData: keepPreviousData,
  })


  // Optimistic for the bulk action only. The optimistic removal stands
  // until the settled refetch, even on a whole-request failure: the server
  // may have committed some rows, so restoring the snapshot would invite a
  // second handover of rows already delivered. The refetch is the truth —
  // committed rows vanish, rows that never landed come back selectable
  // (the selection is left exactly where it was), with their reason under
  // them when the server reported one per row.
  const bulk = useMutation({
    mutationFn: (job: BulkJob) => job.run(job.ids),
    onMutate: async (job) => {
      await queryClient.cancelQueries({ queryKey: key })
      queryClient.setQueryData<InfiniteData<RedemptionsPage>>(key, (old) => without(old, job.ids))
    },
    onError: (_,job) => {
      setNotice(job.verb === 'rejected' ? 'Rejection outcome unknown. Check the queue before trying again.' : UNKNOWN_OUTCOME)
    },
    onSuccess: (result, job) => {
      setDeliverOpen(false)
      if (job.verb === 'rejected' && !result.failed.length) setRejectOpen(false)
      setFailures(Object.fromEntries(result.failed.map((f) => [Number(f.id), f.detail])))
      setSelected(new Set(result.failed.map((f) => Number(f.id))))
      setNotice(summary(result, job.verb))
    },
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: qk.redemptionsPrefix() })
    },
  })

  const rows = queue.data?.pages.flatMap((page) => page.redemptions) ?? []
  const awaiting = status === 'awaiting'
  const ids = [...selected]
  // "+" only while more pages exist; a short final page makes the count exact.
  const countLabel = queue.hasNextPage ? `${rows.length}+` : `${rows.length}`
  const selectedRows = rows.filter((row) => selected.has(row.redemption_id))
  const recipients = selectedRows.map(row => (
    <span key={row.redemption_id} className="block">
      {row.student.full_name} (<span className="num whitespace-nowrap">{row.student.wcode}</span>) · {row.reward.name} · {row.points} points
    </span>
  ))
  const selectedPoints = selectedRows.reduce((sum, row) => sum + row.points, 0)
  // Points are named in the confirmation only when every selected row is
  // among the loaded rows the total was summed from.
  const pointsKnown = selectedRows.length === selected.size

  const selectionError = !bulk.isPending && !pointsKnown
    ? 'Some selected redemptions are no longer visible. Close this dialog, clear the selection and review the queue.'
    : null

  const exportParams = new URLSearchParams({ status, q: query })
  if (rewardId) exportParams.set('reward_id', rewardId)
  if (from) exportParams.set('from', from)
  if (to) exportParams.set('to', to)
  const exportHref = `/api/v1/redemptions.csv?${exportParams.toString()}`

  function chooseStatus(next: RedemptionStatus) {
    setStatus(next)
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
      pointsKnown && prev.size === rows.length && rows.length > 0 ? new Set() : new Set(rows.map((r) => r.redemption_id)),
    )
  }

  // S13: one operation id per intentional delivery batch. Kept while any
  // row is UNRESOLVED (or the request fails) so the retry replays receipts
  // instead of prompting a second handover; cleared once every row is
  // confirmed, so the next batch is a new action.
  const operationRef = useRef<{ key: string; id: string } | null>(null)
  function operationIdFor(list: number[]): string {
    const key = [...list].sort((a, b) => a - b).join(',')
    if (!operationRef.current || operationRef.current.key !== key) {
      const id = newOperationId()
      operationRef.current = { key, id }
    }
    return operationRef.current.id
  }

  function deliver() {
    setNotice(null)
    setFailures({})
    bulk.mutate({
      ids,
      verb: 'delivered',
      run: async (list) => {
        const outcome = await deliverRedemptions(list, operationIdFor(list))
        if (!outcome.failed.some((f) => f.code === 'UNRESOLVED')) {
          operationRef.current = null
        }
        return { done: outcome.delivered, failed: outcome.failed }
      },
    })
  }

  function reject(reason: string) {
    setNotice(null)
    setFailures({})
    bulk.mutate({ ids, verb: 'rejected', run: (list) => rejectEach(list, reason) })
  }

  return (
    <section data-staff-dirty={selected.size > 0} data-discard-on-filter={selected.size > 0}>
      <RewardsSubnav current="redemptions" canReward={me.data?.permissions.includes('reward') ?? false} canRedeem={canRedeem} />

      <h1 className="mt-6 text-xl">Redemptions</h1>
      <p className="mt-1 text-sub text-secondary">
        {queue.isPlaceholderData
          ? 'Updating…'
          : queue.data
            ? awaiting
              ? `${countLabel} ${plural(rows.length, 'redemption')} waiting, oldest first`
              : `${countLabel} ${statusLabel(status).toLowerCase()}`
            : 'Loading redemptions'}
      </p>

      <div className="mt-6 flex flex-wrap items-center gap-3">
        <Segmented label="Filter by status" value={status} options={FILTERS} onChange={chooseStatus} />

        <ExportLink
          href={exportHref}
          className="ml-auto"
        >
          Export CSV
        </ExportLink>

        <div className="w-full max-w-[16rem]">
          <fieldset disabled={selected.size > 0}>
            <SearchField key={selected.size ? 'selected' : 'search'} label="Search redemptions"
              placeholder="Name or W-code" value={query} onQueryChange={setQuery} />
            {selected.size > 0 && <p className="text-sub">Clear the selection to search again.</p>}
          </fieldset>
        </div>
      </div>

      <div className="mt-4 flex flex-wrap gap-3">
        {canListRewards && queryGate(rewards,'rewards')}
        {canListRewards && rewards.data && rewards.data.rewards.length >= 100 &&
          <p role="status">Reward filter shows up to 100 rewards. Choose All rewards and narrow by student or date to include other rewards.</p>}
        {(canListRewards || rewardId) && <div className="w-full max-w-[12rem]">
          <Field label="Reward">
            {(id, invalid) => (
              <Select
                id={id}
                invalid={invalid}
                value={rewardId}
                onChange={(e) => {
                  setRewardId(e.target.value)
                }}
              >
                <option value="">All rewards</option>
                {rewardId && !rewards.data?.rewards.some(r => String(r.reward_id) === rewardId) && <option value={rewardId}>Selected reward</option>}
                {(rewards.data?.rewards ?? []).map((r) => (
                  <option key={r.reward_id} value={r.reward_id}>
                    {r.name}
                  </option>
                ))}
              </Select>
            )}
          </Field>
        </div>}
        <div className="min-w-0 flex-1 basis-36 sm:max-w-[10rem]">
          <Field label="From">
            {(id, invalid) => (
              <TextInput
                id={id}
                invalid={invalid}
                type="date"
                value={from}
                onChange={(e) => {
                  setFrom(e.target.value)
                }}
              />
            )}
          </Field>
        </div>
        <div className="min-w-0 flex-1 basis-36 sm:max-w-[10rem]">
          <Field label="To">
            {(id, invalid) => (
              <TextInput
                id={id}
                invalid={invalid}
                type="date"
                value={to}
                onChange={(e) => {
                  setTo(e.target.value)
                }}
              />
            )}
          </Field>
        </div>
      </div>

      {(query || rewardId || from || to) && (
        <button type="button" className="staff-filter mt-3" disabled={bulk.isPending}
          onClick={() => { setQuery('', ['rewardId', 'from', 'to']) }}>
          Clear filters
        </button>
      )}
      {notice ? (
        <p role="status" className="mt-4 text-sub text-ink">
          {notice}
        </p>
      ) : null}

      <div
        inert={queue.isPlaceholderData || undefined}
        aria-busy={queue.isPlaceholderData || undefined}
        className={['mt-4 border-t border-line', queue.isPlaceholderData ? 'pointer-events-none opacity-60' : ''].join(' ')}
      >
        {queryGate(queue, 'redemptions', { pending: <SkeletonRows /> })}

        {queue.data && !queue.isPlaceholderData && rows.length === 0 ? (
          <div className="py-10">
            {query ? (
              <>
                <p className="text-base text-ink">No redemption matches “{query}”.</p>
                <button type="button" onClick={() => setQuery('')} className={`mt-2 -mx-2 px-2 ${textLinkClass}`}>
                  Clear the search
                </button>
              </>
            ) : rewardId || from || to ? (
              <p className="text-base text-ink">No redemption matches these filters.</p>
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
              <label className="flex items-center gap-3 border-b border-line py-2.5 text-sub text-secondary">
                <input
                  type="checkbox"
                  checked={pointsKnown && selected.size > 0 && selected.size === rows.length}
                  onChange={toggleAll}
                  aria-label="Select all loaded redemptions"
                  className="h-5 w-5 accent-tealdeep"
                />
                Select all loaded ({rows.length})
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

        {!queue.isPlaceholderData && queue.hasNextPage ? (
          <div className="py-4">
            <Button
              variant="secondary"
              size="xs"
              pending={queue.isFetchingNextPage}
              pendingLabel="Loading more"
              onClick={() => queue.fetchNextPage()}
            >
              Load more
            </Button>
          </div>
        ) : null}
      </div>

      {awaiting && selected.size > 0 ? (
        <BulkBar
          count={selected.size}
          busy={bulk.isPending}
          onDeliver={() => setDeliverOpen(true)}
          onReject={() => setRejectOpen(true)}
          onClear={() => setSelected(new Set())}
        />
      ) : null}

      <ConfirmDialog
        open={deliverOpen}
        title={`Deliver ${selected.size} ${plural(selected.size, 'redemption')}?`}
        description={<>{recipients}
          {pointsKnown
            ? `${selected.size} ${plural(selected.size, 'redemption')} will be marked delivered, totalling ${selectedPoints} ${plural(selectedPoints, 'point')}. This cannot be undone.`
            : `${selected.size} ${plural(selected.size, 'redemption')} will be marked delivered. This cannot be undone.`
        }</>}
        variant="primary"
        confirmLabel="Deliver"
        busy={bulk.isPending}
        confirmDisabled={!pointsKnown}
        error={bulk.isError && bulk.variables?.verb === "delivered" ? UNKNOWN_OUTCOME : selectionError}
        onConfirm={deliver}
        onClose={() => setDeliverOpen(false)}
      />

      <RejectSheet
        key={String(rejectOpen)}
        blocked={!pointsKnown}
        error={selectionError ?? (bulk.variables?.verb === 'rejected' && (bulk.isError || Object.keys(failures).length) ? [notice, ...Object.values(failures)].join(' ') : null)}
        open={rejectOpen}
        recipients={recipients}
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
    <li
      className={[
        'flex items-start gap-3 border-b border-line py-3',
        awaiting
          ? 'cursor-pointer transition-[color,background-color,border-color,opacity,transform] duration-140 hover:bg-subtle active:bg-subtle'
          : '',
      ].join(' ')}
      onClick={
        awaiting
          ? (event) => {
              // Tap anywhere on the row selects; the checkbox itself
              // toggles via onChange, so the row must ignore its clicks.
              if (event.target instanceof HTMLInputElement) return
              onToggle()
            }
          : undefined
      }
    >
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
          <span className="num text-sub text-secondary">{row.student.wcode}</span>
        </p>
        <p className="mt-0.5 text-sub text-secondary">
          {row.reward.name} · <span className="num">{row.points}</span> points
        </p>
        <p className="mt-0.5 text-sub text-secondary">
          <span className="num">#{row.redemption_id}</span> · {formatDateTime(row.at)} ·{' '}
          <span className="text-muted">{formatAge(row.age_hours)}</span>
        </p>
        {row.reason ? <p className="mt-0.5 text-sub text-secondary">{row.reason}</p> : null}
        {failure ? (
          <p role="alert" className="mt-1 text-sub text-red">
            {failure}
          </p>
        ) : null}
      </div>

      {awaiting ? null : (
        <p className="shrink-0 pt-0.5 text-sub text-secondary">{statusLabel(row.status)}</p>
      )}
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
    <div className="sticky bottom-2 mt-6 flex flex-wrap items-center gap-1 rounded-xl border border-line material-chrome p-2 sm:bottom-6 sm:gap-4 sm:px-4 sm:py-3 shadow-float animate-rise-in">
      <p className="text-sub text-ink">
        <span className="num">{count}</span> selected
      </p>
      <div className="flex-1" />
      <Button variant="quiet" size="xs" disabled={busy} onClick={onClear}>
        Clear
      </Button>
      <Button variant="dangerQuiet" size="xs" disabled={busy} onClick={onReject}>
        Reject
      </Button>
      <Button size="xs" pending={busy} pendingLabel="Delivering" onClick={onDeliver}>
        Deliver
      </Button>
    </div>
  )
}

// RejectSheet takes the reason before anything is sent. The data model refuses a
// rejection without one, so a bare confirm would only fail on the server.
function RejectSheet({
  blocked,
  recipients,
  error,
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
  blocked: boolean
  recipients: React.ReactNode
  error: string | null
  onConfirm: (reason: string) => void
}) {
  const [reason, setReason] = useState('')
  const trimmed = reason.trim()
  const ready = trimmed.length >= MIN_REASON

  return (
    <BottomDialog
      dismissible={!busy}
      open={open}
      onOpenChange={(next) => {
        if (busy) return
        onOpenChange(next)
        if (!next) {
          setReason('')
        }
      }}
      title={`Reject ${count} ${plural(count, 'redemption')}`}
      description={<>{recipients}Rejecting returns the points and records this reason. You cannot undo this decision.</>}
    >

          {error && <p role="alert">{error}</p>}
          <label htmlFor="reject-reason" className="mt-6 block text-sub font-medium text-ink">
            Reason
          </label>
          <textarea
            id="reject-reason"
            disabled={busy}
            rows={3}
            value={reason}
            onChange={(event) => setReason(event.target.value)}
            className="mt-2 w-full rounded-md border border-line bg-surface p-3 text-base text-ink outline-none focus:border-tealdeep focus:ring-2 focus:ring-tealdeep"
          />
          <p className="mt-2 text-sub text-secondary">At least {MIN_REASON} characters</p>

          <div className="mt-8 flex items-center gap-3">
            <Button
              variant="dangerQuiet"
              pending={busy}
              pendingLabel="Rejecting"
              disabled={!ready || blocked}
              onClick={() => {
                onConfirm(trimmed)
              }}
            >
              Reject
            </Button>
            <Dialog.Close asChild>
              <Button variant="quiet" disabled={busy}>Cancel</Button>
            </Dialog.Close>
          </div>
    </BottomDialog>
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
  const settled = await Promise.allSettled(ids.map((id) => rejectRedemption(id, reason)))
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
