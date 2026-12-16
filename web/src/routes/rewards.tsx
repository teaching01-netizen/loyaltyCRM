import { Pagination, usePage, pageSize } from '../shared/ui/pagination'
import { snackbar } from '../shared/snackbar'
import { useFilter } from '../shared/use-filter'
import { useEffect, useRef, useState, type RefObject } from 'react'
import { Link } from 'react-router-dom'
import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query'
import { textLinkClass } from '../shared/ui/link'
import { createReward, listRewards, updateReward } from '../shared/api/ops/rewards'
import { meQuery } from '../shared/api/ops/session'
import { qk } from '../shared/api/keys'
import type { Reward } from '../shared/api/types'
import { formatDate, plural } from '../shared/format'
import { queryGate } from '../shared/ui/async'
import { Button } from '../shared/ui/button'
import { BottomDialog } from '../shared/ui/dialog'
import { chipClass } from '../shared/ui/chip'
import { ImageUploadField } from '../shared/ui/file-controls'
import { Checkbox, Field, FormActions, FormError, SearchField, TextInput, useEntityForm } from '../shared/ui/form'
import { RichTextEditor } from '../shared/richtext/RichTextEditor'

// The catalogue. Every reward is shown, live or not: a teacher asking why a
// student cannot see a voucher needs to see the voucher and its window.
export function RewardsRoute() {
  const [query, setQuery] = useFilter('query')
  const [editing, setEditing] = useState<Reward | null>(null)
  const [creating, setCreating] = useState(false)
  const [formPending, setFormPending] = useState(false)
  const formRef = useRef<HTMLFormElement>(null)
  const me = useQuery(meQuery)
  const canRedeem = me.data?.permissions.includes('redemption') ?? false
  const canReward = me.data?.permissions.includes('reward') ?? false

  const paging = usePage()
  const rewards = useQuery({
    queryKey: [...qk.rewards(query), paging.page],
    queryFn: () => listRewards(query, paging.page, pageSize),
    placeholderData: keepPreviousData,
  })

  // nextOrdering must come from the whole catalogue, not the searched
  // subset: deriving it from a filtered list can mint a duplicate
  // ordering while a search is showing only low-ordered rewards.
  const allRewards = useQuery({
    queryKey: qk.rewards(''),
    queryFn: () => listRewards(''),
  })
  const nextOrdering =
    (allRewards.data?.rewards.reduce((max, r) => Math.max(max, r.ordering), 0) ?? 0) + 1

  const formOpen = creating || editing !== null
  const closeForm = () => {
    setCreating(false)
    setEditing(null)
    setFormPending(false)
  }

  return (
    <section>
      <RewardsSubnav current="rewards" canRedeem={canRedeem} />

      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="mt-6 text-xl">Rewards</h1>
          <p className="mt-1 text-sub text-secondary">
            {rewards.data
              ? `${rewards.data.rewards.length} ${plural(rewards.data.rewards.length, 'reward')}`
              : 'Loading rewards'}
          </p>
        </div>
        {canReward ? (
          <Button
            variant="primary" size="sm"
            className="shrink-0"
            onClick={() => {
              setCreating(true)
              setEditing(null)
              setFormPending(false)
            }}
          >
            New reward
          </Button>
        ) : null}
      </div>

      {formOpen ? (
        <BottomDialog
          open
          dismissible={!formPending}
          onOpenChange={(next) => {
            if (!next && !formPending) {
              closeForm()
            }
          }}
          title={editing ? 'Edit reward' : 'New reward'}
          onOpenAutoFocus={(event) => {
            event.preventDefault()
            formRef.current?.querySelector<HTMLInputElement>('[data-first-field]')?.focus()
          }}
        >
          <RewardForm
            key={editing?.reward_id ?? 'new'}
            reward={editing}
            nextOrdering={nextOrdering}
            formRef={formRef}
            onPendingChange={setFormPending}
            onDone={closeForm}
          />
        </BottomDialog>
      ) : null}

      <div className="mt-6 max-w-search">
        <SearchField label="Search rewards" value={query} onQueryChange={setQuery} placeholder="Search rewards" />
      </div>

      {rewards.isPlaceholderData && <p role="status">Updating rewards…</p>}
      <div inert={rewards.isPlaceholderData || undefined} aria-busy={rewards.isPlaceholderData} className="mt-6 border-t border-line">
        {queryGate(rewards, 'rewards', { pending: <SkeletonRows /> })}

        {rewards.data && rewards.data.rewards.length === 0 ? (
          <div className="py-10">
            {query ? (
              <>
                <p className="text-base text-ink">No reward matches “{query}”.</p>
                <button type="button" onClick={() => setQuery('')} className={`mt-2 -mx-2 px-2 ${textLinkClass}`}>
                  Clear the search
                </button>
              </>
            ) : (
              <>
                <p className="text-base text-ink">No rewards yet.</p>
                <p className="mt-1 text-sub text-secondary">Rewards appear here once a coordinator adds one.</p>
              </>
            )}
          </div>
        ) : null}

        <ul>
          {rewards.data?.rewards.map((reward) => (
            <RewardRow
              key={reward.reward_id}
              reward={reward}
              onEdit={
                canReward
                  ? () => {
                      setEditing(reward)
                      setCreating(false)
                      setFormPending(false)
                    }
                  : undefined
              }
            />
          ))}
        </ul>
        {rewards.data && <Pagination {...paging} total={rewards.data.total ?? rewards.data.rewards.length} disabled={rewards.isPlaceholderData} />}
      </div>
    </section>
  )
}

// RewardsSubnav is the two-destination switch. Redemptions only appears for a
// role that holds the permission; the API enforces it again regardless.
export function RewardsSubnav({ current, canRedeem, canReward = true }: { canReward?: boolean; current: 'rewards' | 'redemptions'; canRedeem: boolean }) {
  return (
    <nav aria-label="Rewards sections" className="flex items-center gap-1">
      {canReward && <SubTab to="/rewards" active={current === 'rewards'}>
        Rewards
      </SubTab>}
      {canRedeem ? (
        <SubTab to="/rewards/redemptions" active={current === 'redemptions'}>
          Redemptions
        </SubTab>
      ) : null}
    </nav>
  )
}

function SubTab({ to, active, children }: { to: string; active: boolean; children: React.ReactNode }) {
  return (
    <Link
      to={to}
      aria-current={active ? 'page' : undefined}
      className={chipClass(active)}
    >
      {children}
    </Link>
  )
}

function RewardRow({ reward, onEdit }: { reward: Reward; onEdit?: () => void }) {
  const ended = reward.state === 'ended' || reward.state === 'inactive'

  return (
    <li className="flex items-start gap-3 border-b border-line py-3 sm:items-center sm:gap-4">
      <div className="aspect-[3/2] w-20 shrink-0 overflow-hidden rounded-md border border-line bg-subtle sm:w-24">
        {reward.image_url ? (
          <img
            src={reward.image_url}
            alt=""
            loading="lazy"
            decoding="async"
            onError={(event) => event.currentTarget.remove()}
            className="h-full w-full object-cover"
          />
        ) : null}
      </div>

      <div className="min-w-0 flex-1">
        <p className={['truncate text-md font-medium', ended ? 'text-secondary' : 'text-ink'].join(' ')}>
          {reward.name}
        </p>
        <p className="mt-0.5 text-sub text-secondary">
          {formatDate(reward.starts_on)} to {formatDate(reward.ends_on)}
        </p>
        {/* Phones have no room for four columns beside the name; the same
            facts sit under it and the wide table returns at sm. */}
        <p className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-sub text-secondary sm:hidden">
          <span>
            <span className="num text-ink">{reward.points}</span> points
          </span>
          <span>
            <span className="num text-ink">{reward.redeemed}</span> redeemed
          </span>
          <RewardState reward={reward} />
        </p>
      </div>

      <p className="hidden shrink-0 text-sub text-secondary sm:block">
        <span className="num text-ink">{reward.points}</span> points
      </p>

      <p className="hidden shrink-0 text-sub text-secondary sm:block">
        <span className="num text-ink">{reward.redeemed}</span> redeemed
      </p>

      <div className="hidden w-[7rem] shrink-0 justify-end sm:flex">
        <RewardState reward={reward} />
      </div>

      {onEdit ? (
        <Button variant="secondary" size="xs" className="shrink-0" onClick={onEdit}>
          Edit
        </Button>
      ) : null}
    </li>
  )
}

function RewardState({ reward }: { reward: Reward }) {
  return (
    <span className="inline-flex shrink-0 items-center gap-1.5 text-sub text-secondary">
      {reward.state === 'live' ? (
        <span aria-hidden="true" className="h-1.5 w-1.5 rounded-full bg-teal" />
      ) : null}
      <span className={reward.state === 'live' ? 'text-tealdeep' : undefined}>{stateLabel(reward)}</span>
    </span>
  )
}

function SkeletonRows() {
  return (
    <ul aria-hidden="true">
      {[0, 1, 2, 3].map((i) => (
        <li key={i} className="flex items-start gap-3 border-b border-line py-3 sm:items-center sm:gap-4">
          <div className="aspect-[3/2] w-20 shrink-0 rounded-md bg-subtle sm:w-24" />
          <div className="flex-1">
            <div className="h-4 w-1/2 rounded-sm bg-subtle" />
            <div className="mt-2 h-3 w-1/3 rounded-sm bg-subtle" />
          </div>
        </li>
      ))}
    </ul>
  )
}

function stateLabel(reward: Reward): string {
  switch (reward.state) {
    case 'live':
      return 'Live'
    case 'upcoming':
      return `Starts ${formatDate(reward.starts_on)}`
    case 'ended':
      return 'Ended'
    case 'inactive':
      return 'Inactive'
  }
}

// RewardForm creates and edits catalogue entries. Deactivation lives
// here as the Active checkbox: an inactive reward leaves the student
// catalogue but its redemption history stays intact.
function RewardForm({
  reward,
  nextOrdering,
  formRef,
  onPendingChange,
  onDone,
}: {
  reward: Reward | null
  nextOrdering: number
  formRef: RefObject<HTMLFormElement | null>
  onPendingChange: (pending: boolean) => void
  onDone: () => void
}) {
  const queryClient = useQueryClient()
  const [name, setName] = useState(reward?.name ?? '')
  const [description, setDescription] = useState(reward?.description ?? '')
  const [imageUrl, setImageUrl] = useState(reward?.image_url ?? '')
  const [points, setPoints] = useState(reward ? String(reward.points) : '')
  const [startsOn, setStartsOn] = useState(reward?.starts_on ?? '')
  const [endsOn, setEndsOn] = useState(reward?.ends_on ?? '')
  const [ordering, setOrdering] = useState(reward ? String(reward.ordering) : String(nextOrdering))
  const [active, setActive] = useState(reward?.is_active ?? true)

  const { error, fields, submit, pending, confirmation } = useEntityForm({
    deactivate: reward?.is_active && !active && {
      label: 'Deactivate reward',
      consequence: `${reward.name} will no longer be available for students to redeem.`,
    },
    submit: async () => {
      const body = {
        name,
        description,
        image_url: imageUrl,
        points: Number(points),
        starts_on: startsOn,
        ends_on: endsOn,
        is_active: active,
        ordering: Number(ordering),
      }
      return reward ? updateReward(reward.reward_id, body) : createReward(body)
    },
    fallback: 'The reward could not be saved. Try again.',
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: qk.rewardsPrefix() })
      snackbar.show('Reward saved.')
      onDone()
    },
  })

  useEffect(() => {
    onPendingChange(pending)
  }, [pending, onPendingChange])

  return (
    <form ref={formRef} onSubmit={submit}
      data-staff-dirty={description !== (reward?.description ?? '') || imageUrl !== (reward?.image_url ?? '')}>
      {confirmation}
      <div className="mt-6 grid gap-5 md:grid-cols-2">
        <div className="md:col-span-2">
          <Checkbox label="Active" checked={active} onChange={setActive} />
        </div>

        <div className="md:col-span-2">
          <Field label="Name" error={fields.name}>
            {(id, invalid) => (
              <TextInput data-first-field id={id} invalid={invalid} value={name} onChange={(e) => setName(e.target.value)} />
            )}
          </Field>
        </div>

        <div className="md:col-span-2">
          <Field label="Description" helper="Optional. Shown to students considering this reward.">
            {(id) => (
              <RichTextEditor id={id} ariaLabel="Description" value={description} onChange={setDescription} />
            )}
          </Field>
        </div>

        <Field label="Starts on" error={fields.starts_on}>
          {(id, invalid) => (
            <TextInput id={id} invalid={invalid} type="date" value={startsOn} onChange={(e) => setStartsOn(e.target.value)} />
          )}
        </Field>

        <Field label="Ends on" error={fields.ends_on}>
          {(id, invalid) => (
            <TextInput id={id} invalid={invalid} type="date" value={endsOn} onChange={(e) => setEndsOn(e.target.value)} />
          )}
        </Field>

        <div className="md:col-span-2">
          <ImageUploadField
            label="Reward image"
            value={imageUrl}
            onChange={setImageUrl}
            helper="Upload a PNG or JPEG, or paste a link."
          />
          {imageUrl.trim() ? (
            <img
              src={imageUrl}
              alt=""
              className="mt-3 h-16 w-28 rounded-md border border-line object-cover"
              onError={(event) => event.currentTarget.remove()}
            />
          ) : null}
        </div>

        <Field label="Points" helper="What a student pays to redeem this reward." error={fields.points}>
          {(id, invalid) => (
            <TextInput
              id={id}
              invalid={invalid}
              type="number"
              min={1}
              value={points}
              onChange={(e) => setPoints(e.target.value)}
            />
          )}
        </Field>

        <Field label="Display order" helper="Lower shows first in the catalogue." error={fields.ordering}>
          {(id, invalid) => (
            <TextInput
              id={id}
              invalid={invalid}
              type="number"
              min={0}
              value={ordering}
              onChange={(e) => setOrdering(e.target.value)}
            />
          )}
        </Field>
      </div>

      <div className="mt-6 space-y-4">
        <FormError message={error} />
        <FormActions
          submitLabel={reward ? 'Save reward' : 'Create reward'}
          busy={pending}
        />
      </div>
    </form>
  )
}
