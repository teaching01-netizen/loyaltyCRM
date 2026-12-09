import { useState } from 'react'
import { Link } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { api } from '../shared/api/client'
import { meQuery } from '../shared/api/me'
import { qk } from '../shared/api/keys'
import type { Reward } from '../shared/api/types'
import { formatDate, plural } from '../shared/format'
import { queryGate } from '../shared/ui/async'

// The catalogue. Every reward is shown, live or not: a teacher asking why a
// student cannot see a voucher needs to see the voucher and its window.
export function RewardsRoute() {
  const [query, setQuery] = useState('')
  const me = useQuery(meQuery)
  const canRedeem = me.data?.permissions.includes('redemption') ?? false

  const rewards = useQuery({
    queryKey: qk.rewards(query),
    queryFn: () => api<{ rewards: Reward[] }>(`/rewards?q=${encodeURIComponent(query)}`),
  })

  return (
    <section>
      <RewardsSubnav current="rewards" canRedeem={canRedeem} />

      <h1 className="mt-6 text-xl">Rewards</h1>
      <p className="mt-1 text-sub text-muted">
        {rewards.data
          ? `${rewards.data.rewards.length} ${plural(rewards.data.rewards.length, 'reward')}`
          : 'Loading rewards'}
      </p>

      <label className="mt-6 block">
        <span className="sr-only">Search rewards</span>
        <input
          type="search"
          placeholder="Search rewards"
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          className="h-10 w-full max-w-[24rem] rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep"
        />
      </label>

      <div className="mt-6 border-t border-line">
        {queryGate(rewards, 'rewards', { pending: <SkeletonRows /> })}

        {rewards.data && rewards.data.rewards.length === 0 ? (
          <div className="py-10">
            {query ? (
              <>
                <p className="text-base text-ink">No reward matches “{query}”.</p>
                <button type="button" onClick={() => setQuery('')} className="mt-2 text-sub text-tealdeep">
                  Clear the search
                </button>
              </>
            ) : (
              <>
                <p className="text-base text-ink">No rewards yet.</p>
                <p className="mt-1 text-sub text-muted">Rewards appear here once a coordinator adds one.</p>
              </>
            )}
          </div>
        ) : null}

        <ul>
          {rewards.data?.rewards.map((reward) => (
            <RewardRow key={reward.reward_id} reward={reward} />
          ))}
        </ul>
      </div>
    </section>
  )
}

// RewardsSubnav is the two-destination switch. Redemptions only appears for a
// role that holds the permission; the API enforces it again regardless.
export function RewardsSubnav({ current, canRedeem }: { current: 'rewards' | 'redemptions'; canRedeem: boolean }) {
  return (
    <nav aria-label="Rewards sections" className="flex items-center gap-1">
      <SubTab to="/rewards" active={current === 'rewards'}>
        Rewards
      </SubTab>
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
      className={[
        'inline-flex h-8 items-center rounded-md px-3 text-sub transition-colors duration-140',
        active ? 'bg-tealsoft text-tealdeep' : 'text-muted hover:text-ink',
      ].join(' ')}
    >
      {children}
    </Link>
  )
}

function RewardRow({ reward }: { reward: Reward }) {
  const ended = reward.state === 'ended' || reward.state === 'inactive'

  return (
    <li className="flex items-center gap-4 border-b border-line py-3">
      {reward.image_url ? (
        <img
          src={reward.image_url}
          alt=""
          loading="lazy"
          className="aspect-[3/2] w-24 shrink-0 rounded-md object-cover"
        />
      ) : null}

      <div className="min-w-0 flex-1">
        <p className={['truncate text-md font-medium', ended ? 'text-muted' : 'text-ink'].join(' ')}>
          {reward.name}
        </p>
        <p className="mt-0.5 text-sub text-muted">
          {formatDate(reward.starts_on)} to {formatDate(reward.ends_on)}
        </p>
      </div>

      <p className="shrink-0 text-sub text-muted">
        <span className="num text-ink">{reward.points}</span> points
      </p>

      <p className="shrink-0 text-sub text-muted">
        <span className="num text-ink">{reward.redeemed}</span> redeemed
      </p>

      <p className="flex w-[7rem] shrink-0 items-center justify-end gap-1.5 text-sub text-muted">
        {reward.state === 'live' ? (
          <span aria-hidden="true" className="h-1.5 w-1.5 rounded-full bg-teal" />
        ) : null}
        <span className={reward.state === 'live' ? 'text-tealdeep' : undefined}>{stateLabel(reward)}</span>
      </p>
    </li>
  )
}

function SkeletonRows() {
  return (
    <ul aria-hidden="true">
      {[0, 1, 2, 3].map((i) => (
        <li key={i} className="flex items-center gap-4 border-b border-line py-3">
          <div className="h-12 w-24 rounded-md bg-subtle" />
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
