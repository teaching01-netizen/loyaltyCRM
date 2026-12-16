import { snackbar } from '../shared/snackbar'
import { useFilter } from '../shared/use-filter'
import { queryGate } from '../shared/ui/async'
import { useEffect, useRef, useState, type RefObject } from 'react'
import { keepPreviousData, useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { problemDetail } from '../shared/api/client'
import { awardCampaignPoints, createCampaign, listCampaignRecipients, listCampaigns, updateCampaign } from '../shared/api/ops/campaigns'
import { searchStudents } from '../shared/api/ops/students'
import { qk } from '../shared/api/keys'
import { formatDateTime } from '../shared/format'
import type { BulkFailure, Campaign, CampaignDraft, CampaignKind, Student } from '../shared/api/types'
import { ConfirmDialog, Checkbox, Field, FormActions, FormError, Select, TextInput, useEntityForm } from '../shared/ui/form'
import { Button } from '../shared/ui/button'
import { Segmented } from '../shared/ui/segmented'
import { BottomDialog } from '../shared/ui/dialog'
import { ImportButton, TemplateLink } from '../shared/ui/file-controls'
import { newOperationId } from '../shared/operation-id'

const KINDS: { value: CampaignKind; label: string; hint: string }[] = [
  { value: 'attendance', label: 'Attendance', hint: 'Earned by scanning into a class' },
  { value: 'enrollment', label: 'Enrolment', hint: 'Earned by joining a course' },
  { value: 'normal', label: 'Normal', hint: 'Awarded by hand' },
  { value: 'specify_course', label: 'Specific course', hint: 'Awarded inside one course' },
]

const RECIPIENTS_PAGE_SIZE = 20

// Campaigns is the admin table. A campaign is a rule, not a screen, so this is
// the only page that shows one on its own.
export function AdminCampaignsRoute() {
  const queryClient = useQueryClient()
  const [editing, setEditing] = useState<Campaign | null>(null)
  const [awarding, setAwarding] = useState<Campaign | null>(null)
  const [creating, setCreating] = useState(false)
  const [kind, setKind] = useFilter<string>('kind', '', ['', ...KINDS.map(k => k.value)])
  const [formPending, setFormPending] = useState(false)
  const nameRef = useRef<HTMLDivElement>(null)

  const campaigns = useQuery({
    queryKey: qk.campaigns(kind),
    queryFn: () => listCampaigns(kind),
    placeholderData: keepPreviousData,
  })

  const [search, setSearch] = useFilter('search')
  const matches = campaigns.data?.campaigns.filter(campaign =>
    `${campaign.code ?? ''} ${campaign.name}`.toLowerCase().includes(search.trim().toLowerCase()))

  // One panel at a time: opening a form closes Give points and vice versa,
  // so the two dialogs can never stack or act on the wrong row.
  const closeForm = () => {
    setCreating(false)
    setEditing(null)
    setFormPending(false)
  }
  const openCreate = () => {
    setAwarding(null)
    setEditing(null)
    setCreating(true)
    setFormPending(false)
  }
  const openEdit = (campaign: Campaign) => {
    setAwarding(null)
    setCreating(false)
    setEditing(campaign)
    setFormPending(false)
  }
  const openAward = (campaign: Campaign) => {
    setEditing(null)
    setCreating(false)
    setAwarding(campaign)
  }

  return (
    <section>
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-xl">Campaigns</h1>
          {queryGate(campaigns, 'campaigns')}
          <p className="mt-1 text-sub text-secondary">Point rules. A course meets one through its classes.</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <TemplateLink kind="campaigns" />
          <ImportButton path="/imports/campaigns" onDone={() => void queryClient.invalidateQueries({ queryKey: qk.campaignsPrefix() })} />
          <Button variant="primary" size="sm" onClick={openCreate}>
            New campaign
          </Button>
        </div>
      </div>

      <div className="mt-6 flex flex-wrap items-center gap-3">
        <input type="search" className="staff-search" placeholder="Campaign name or code"
          aria-label="Search campaigns" value={search} onChange={event => setSearch(event.target.value)} />
        <Segmented
          label="Filter by kind"
          value={kind}
          options={[
            { value: '', label: 'All' },
            ...KINDS.map((k) => ({ value: k.value, label: k.label })),
          ]}
          onChange={setKind}
        />
        {campaigns.isPlaceholderData ? (
          <span role="status" className="text-sub text-secondary">
            Updating…
          </span>
        ) : null}
      </div>

      <div
        inert={campaigns.isPlaceholderData || undefined}
        className={`staff-list campaigns-list mt-4${campaigns.isPlaceholderData ? ' opacity-60' : ''}`}
        aria-busy={campaigns.isPlaceholderData || undefined}
      >
        {matches?.length === 0 && !!campaigns.data?.campaigns.length && (
          <p className="py-6" role="status">No matching campaigns. <button className="underline" onClick={() => setSearch('')}>Clear search</button></p>
        )}
        {matches?.map((campaign) => (
          <div key={campaign.campaign_id} className="flex items-center gap-4 border-b border-line py-3">
            <p className="num w-16 shrink-0 text-sub font-medium text-ink">{campaign.code || '—'}</p>

            <div className="min-w-0 flex-1">
              <p className="truncate text-base font-medium text-ink">{campaign.name}</p>
              <p className="mt-0.5 text-sub text-secondary">{kindLabel(campaign.kind)}</p>
            </div>

            <p className="shrink-0 text-sub text-secondary">
              <span className="num text-ink">{campaign.points}</span> points
            </p>

            <p className="w-28 shrink-0 text-right text-sub text-secondary">
              {campaign.limit_per_student ? `Max ${campaign.limit_per_student}` : 'Unlimited'}
            </p>

            <p className="flex w-24 shrink-0 justify-end">
              <span
                className={[
                  'inline-flex shrink-0 items-center gap-1.5 rounded-pill border px-3 py-1 text-sub font-medium',
                  campaign.is_active
                    ? 'border-tealdeep/40 bg-tealsoft text-tealdeep'
                    : 'border-line bg-subtle text-secondary',
                ].join(' ')}
              >
                <span
                  aria-hidden="true"
                  className={`h-1.5 w-1.5 rounded-full ${campaign.is_active ? 'bg-teal' : 'bg-muted'}`}
                />
                {campaign.is_active ? 'Active' : 'Inactive'}
              </span>
            </p>

            {campaign.kind === 'attendance' ? (
              <span className="w-24 shrink-0 text-right text-sub text-secondary">From a class</span>
            ) : (
              <Button variant="secondary" size="sm" className="shrink-0" onClick={() => openAward(campaign)}>
                Give points
              </Button>
            )}

            <Button variant="secondary" size="xs" className="shrink-0" onClick={() => openEdit(campaign)}>
              Edit
            </Button>
          </div>
        ))}

        {campaigns.data && !campaigns.isPlaceholderData && campaigns.data.campaigns.length === 0 ? (
          <p className="py-10 text-base text-ink">No campaigns of that kind yet.</p>
        ) : null}
      </div>

      {awarding ? (
        <AwardCampaignDialog
          key={awarding.campaign_id}
          campaign={awarding}
          onClose={() => setAwarding(null)}
        />
      ) : null}

      {creating || editing ? (
        <BottomDialog
          open
          dismissible={!formPending}
          onOpenChange={(next) => {
            if (!next && !formPending) {
              closeForm()
            }
          }}
          title={editing ? 'Edit campaign' : 'New campaign'}
          onOpenAutoFocus={(event) => {
            event.preventDefault()
            // TextInput takes no ref (and shared form.tsx is off-limits),
            // so focus the sole input inside the Name field wrapper.
            nameRef.current?.querySelector('input')?.focus()
          }}
        >
          <CampaignForm
            key={editing?.campaign_id ?? 'new'}
            campaign={editing}
            nameRef={nameRef}
            onPendingChange={setFormPending}
            onDone={closeForm}
          />
        </BottomDialog>
      ) : null}
    </section>
  )
}

function CampaignForm({
  campaign,
  onDone,
  onPendingChange,
  nameRef,
}: {
  campaign: Campaign | null
  onDone: () => void
  onPendingChange: (pending: boolean) => void
  nameRef: RefObject<HTMLDivElement | null>
}) {
  const queryClient = useQueryClient()
  const [name, setName] = useState(campaign?.name ?? '')
  const [code, setCode] = useState(campaign?.code ?? '')
  const [kind, setKind] = useState<CampaignKind>(campaign?.kind ?? 'attendance')
  const [points, setPoints] = useState(String(campaign?.points ?? 10))
  const [limit, setLimit] = useState(
    campaign?.limit_per_student ? String(campaign.limit_per_student) : '',
  )
  const [active, setActive] = useState(campaign?.is_active ?? true)

  const { error, fields, submit, pending, confirmation } = useEntityForm({
    deactivate: campaign?.is_active && !active && {
      label: 'Deactivate campaign',
      consequence: `${campaign.name} will stop issuing new points.`,
    },
    submit: async () => {
      const body: CampaignDraft = {
        code,
        name,
        kind,
        points: Number(points),
        limit_per_student: limit ? Number(limit) : null,
        is_active: active,
      }
      return campaign ? updateCampaign(campaign.campaign_id, body) : createCampaign(body)
    },
    fallback: 'The campaign could not be saved. Try again.',
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: qk.campaignsPrefix() })
      snackbar.show('Campaign saved.')
      onDone()
    },
  })

  // The dialog shell lives in the route, so pending is reported up to
  // gate its dismissal while a save is in flight.
  useEffect(() => {
    onPendingChange(pending)
  }, [pending, onPendingChange])

  return (
    <form onSubmit={submit}>
      {confirmation}
      <div className="mt-6 grid gap-5 md:grid-cols-2">
        <div className="md:col-span-2" ref={nameRef}>
          <Field label="Name" error={fields.name}>
            {(id, invalid) => (
              <TextInput id={id} invalid={invalid} value={name} onChange={(e) => setName(e.target.value)} />
            )}
          </Field>
        </div>

        <Field label="Code" helper="Optional, unique. The Warwick source uses C0001 style codes." error={fields.code}>
          {(id, invalid) => (
            <TextInput id={id} invalid={invalid} value={code} onChange={(e) => setCode(e.target.value)} />
          )}
        </Field>

        <Field label="Kind" error={fields.kind}>
          {(id, invalid) => (
            <Select id={id} invalid={invalid} value={kind} onChange={(e) => setKind(e.target.value as CampaignKind)}>
              {KINDS.map((k) => (
                <option key={k.value} value={k.value}>
                  {k.label}
                </option>
              ))}
            </Select>
          )}
        </Field>

        <Field label="Points" error={fields.points}>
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

        <Field label="Limit per student" helper="Blank means unlimited." error={fields.limit_per_student}>
          {(id, invalid) => (
            <TextInput
              id={id}
              invalid={invalid}
              type="number"
              min={1}
              value={limit}
              onChange={(e) => setLimit(e.target.value)}
            />
          )}
        </Field>

        <div className="md:col-span-2">
          <Checkbox label="Active" checked={active} onChange={setActive} />
        </div>
      </div>

      <div className="mt-6 space-y-4">
        <FormError message={error} />
        <FormActions
          submitLabel={campaign ? 'Save campaign' : 'Create campaign'}
          busy={pending}
        />
      </div>
    </form>
  )
}

function kindLabel(kind: CampaignKind): string {
  return KINDS.find((k) => k.value === kind)?.label ?? kind
}


// AwardCampaignDialog gives one campaign's points to named students. The amount
// is the campaign's: the dialog shows it and never asks for it, so a coordinator
// cannot award 5000 against a 10 point rule.
function AwardCampaignDialog({ campaign, onClose }: { campaign: Campaign; onClose: () => void }) {
  const queryClient = useQueryClient()
  const searchRef = useRef<HTMLInputElement>(null)
  const awardImportPath = '/imports/campaign-awards?campaign_id=' + campaign.campaign_id
  const [query, setQuery] = useState('')
  const [review, setReview] = useState(false)
  const operation = useRef<string | null>(null)
  const [chosen, setChosen] = useState<Student[]>([])
  const [error, setError] = useState<string | null>(null)
  const [result, setResult] = useState<{ awarded: string[]; failed: BulkFailure[] } | null>(null)

  const search = useQuery({
    queryKey: qk.students(query),
    queryFn: () => searchStudents(query),
    enabled: query.trim().length >= 2,
    staleTime: 30_000,
  })

  // The recipients history loads with the sheet: the dialog mounts only
  // while awarding, so this query is the sheet-open fetch. Its key is local
  // (keys.ts is frozen this wave), mirroring the redemptions local key.
  const recipients = useInfiniteQuery({
    queryKey: ['campaign-recipients', campaign.campaign_id] as const,
    queryFn: ({ pageParam }) =>
      listCampaignRecipients(campaign.campaign_id, pageParam, RECIPIENTS_PAGE_SIZE),
    initialPageParam: undefined as number | undefined,
    // The server returns a cursor for any non-empty page, so a short page
    // is the last one (same reasoning as the redemptions queue).
    getNextPageParam: (last) =>
      last.recipients.length < RECIPIENTS_PAGE_SIZE ? undefined : (last.next_cursor ?? undefined),
  })
  const recipientRows = recipients.data?.pages.flatMap((page) => page.recipients) ?? []

  function refreshAwards() {
    for (const queryKey of [['campaign-recipients', campaign.campaign_id], qk.campaignsPrefix(), ['balances'], ['movement'], ['ledger']]) {
      void queryClient.invalidateQueries({ queryKey })
    }
  }

  const award = useMutation({
    mutationFn: (students: Student[]) => {
      operation.current ??= newOperationId()
      return awardCampaignPoints(campaign.campaign_id, students.map(student => student.student_id), operation.current)
    },
    onSuccess: (data) => {
      setError(null)
      setResult(data)
      const refused = new Set(data.failed.map(f => f.id))
      setChosen(current => current.filter(student => refused.has(student.student_id)))
      if (!refused.size) operation.current = null
      refreshAwards()
    },
    onError: (err) => {
      setResult(null)
      setError(problemDetail(err, 'Award outcome unknown. Check the recipients below before retrying.'))
      refreshAwards()
    },
  })

  return (
    <BottomDialog
      open
      dismissible={!award.isPending}
      dirty={chosen.length > 0}
      discardMessage="Your selection of students will be lost."
      onOpenChange={next => { if (!next) onClose() }}
      title={campaign.name}
      description={`${campaign.points} points each`}
      onOpenAutoFocus={(event) => {
        event.preventDefault()
        searchRef.current?.focus()
      }}
    >
      <div className="mt-4 flex flex-wrap gap-2">
        <TemplateLink kind="campaign-awards" />
        <ImportButton path={awardImportPath} label="Import W-codes" onDone={refreshAwards} />
      </div>
      <label className="mt-4 block">
        <span className="mb-2 block text-sub font-medium text-ink">Find a student</span>
        <input
          ref={searchRef}
          type="search"
          placeholder="W-code, name or nickname"
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          className="h-11 md:h-10 w-full rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep focus:ring-2 focus:ring-tealdeep"
        />
      </label>

      {query.trim().length >= 2 && queryGate(search, 'students')}
      {query.trim().length >= 2 && search.data && search.data.students.length >= 20 &&
        <p role="status">Showing the first 20 matches. Narrow your search to find another student.</p>}
      {search.data && query.trim().length >= 2 ? (
        <ul className="mt-2 max-h-56 overflow-y-auto">
          {search.data.students.map((student) => {
            const already = chosen.some((row) => row.student_id === student.student_id)
            return (
              <li key={student.student_id}>
                <button
                  type="button"
                  disabled={already || award.isPending}
                  onClick={() => setChosen((current) => [...current, student])}
                  className="flex w-full items-baseline gap-2 border-b border-line py-2 text-left transition-[color,background-color,border-color,opacity,transform] duration-140 hover:bg-subtle disabled:opacity-40"
                >
                  <span className="min-w-0 flex-1 truncate text-base text-ink">{student.full_name}</span>
                  <span className="num shrink-0 text-sub text-secondary">{student.wcode}</span>
                  <span className="shrink-0 text-sub text-tealdeep">{already ? 'Added' : 'Add'}</span>
                </button>
              </li>
            )
          })}
        </ul>
      ) : null}

      {chosen.length > 0 ? (
        <ul className="mt-4 flex flex-wrap gap-2">
          {chosen.map((student) => (
            <li key={student.student_id}>
              <button
                type="button"
                disabled={award.isPending}
                onClick={() =>
                  setChosen((current) => current.filter((row) => row.student_id !== student.student_id))
                }
                className="inline-flex min-h-11 md:min-h-8 items-center rounded-pill border border-line bg-subtle px-3 text-sub text-ink"
              >
                <span className="num whitespace-nowrap">{student.wcode}</span> remove
              </button>
            </li>
          ))}
        </ul>
      ) : null}

      <ConfirmDialog open={review} variant="primary" title={`Give ${campaign.points * chosen.length} points from ${campaign.name}?`}
        description={<>{chosen.map(s => <span className="block" key={s.student_id}>{s.full_name} · <span className="num whitespace-nowrap">{s.wcode}</span> · {campaign.points} points</span>)}Each award stays in the ledger.</>}
        confirmLabel="Record awards" onClose={() => setReview(false)}
        onConfirm={() => { setReview(false); award.mutate(chosen) }} />
      {error ? (
        <p role="alert" className="mt-3 text-sub text-red">
          {error}
        </p>
      ) : null}

      {result ? (
        <div className="mt-4">
          <p className="text-base text-ink">
            {result.awarded.length} awarded, {result.failed.length} refused
          </p>
          {result.failed.length > 0 ? (
            <ul className="mt-1">
              {result.failed.map((failure) => (
                <li key={failure.id} className="num text-sub text-secondary">
                  {award.variables?.find(student => student.student_id === failure.id)?.wcode ?? 'Student'}: {failure.detail}
                </li>
              ))}
            </ul>
          ) : null}
        </div>
      ) : null}

      <Button
        className="mt-6 w-full"
        pending={award.isPending}
        pendingLabel="Awarding"
        disabled={chosen.length === 0}
        onClick={() => setReview(true)}
      >
        Give {campaign.points} points to {chosen.length || 'nobody yet'}
      </Button>

      <div className="mt-8">
        <h3 className="text-base font-medium text-ink">Recipients</h3>
        {recipients.isPending ? (
          <p className="mt-3 text-sub text-secondary">Loading recipients…</p>
        ) : recipients.isError ? (
          <p role="alert" className="mt-3 text-sub text-red">
            {problemDetail(recipients.error, 'Recipients could not be loaded.')}
            <Button variant="quiet" onClick={() => void recipients.refetch()}>Try again</Button>
          </p>
        ) : recipientRows.length === 0 ? (
          <p className="mt-3 text-sub text-secondary">No recipients yet.</p>
        ) : (
          <>
            <ul className="mt-3 border-t border-line">
              {recipientRows.map((row) => (
                <li key={row.entry_id} className="flex items-baseline gap-3 border-b border-line py-2.5">
                  <div className="min-w-0 flex-1">
                    <p className="break-words text-base text-ink">
                      {row.full_name} <span className="num text-sub text-secondary">{row.wcode}</span>
                    </p>
                    <p className="mt-0.5 text-sub text-secondary">
                      By {row.by || '—'} · {formatDateTime(row.at)}
                    </p>
                  </div>
                  <span className="num shrink-0 text-sub text-ink">{row.points} points</span>
                </li>
              ))}
            </ul>
            {recipients.hasNextPage ? (
              <div className="mt-4">
                <Button
                  variant="secondary"
                  size="sm"
                  pending={recipients.isFetchingNextPage}
                  pendingLabel="Loading more"
                  onClick={() => void recipients.fetchNextPage()}
                >
                  Load more
                </Button>
              </div>
            ) : null}
          </>
        )}
      </div>
    </BottomDialog>
  )
}

