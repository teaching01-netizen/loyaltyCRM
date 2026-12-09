import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, post, put, ProblemError } from '../shared/api/client'
import { qk } from '../shared/api/keys'
import type { BulkFailure, Campaign, CampaignDraft, CampaignKind, Student } from '../shared/api/types'
import { Checkbox, Field, FormActions, FormError, Select, TextInput } from '../shared/ui/form'

const KINDS: { value: CampaignKind; label: string; hint: string }[] = [
  { value: 'attendance', label: 'Attendance', hint: 'Earned by scanning into a class' },
  { value: 'enrollment', label: 'Enrolment', hint: 'Earned by joining a course' },
  { value: 'normal', label: 'Normal', hint: 'Awarded by hand' },
  { value: 'specify_course', label: 'Specific course', hint: 'Awarded inside one course' },
]

// Campaigns is the admin table. A campaign is a rule, not a screen, so this is
// the only page that shows one on its own.
export function AdminCampaignsRoute() {
  const [editing, setEditing] = useState<Campaign | null>(null)
  const [awarding, setAwarding] = useState<Campaign | null>(null)
  const [creating, setCreating] = useState(false)
  const [kind, setKind] = useState('')

  const campaigns = useQuery({
    queryKey: qk.campaigns(kind),
    queryFn: () => api<{ campaigns: Campaign[] }>(`/campaigns${kind ? `?kind=${kind}` : ''}`),
  })

  return (
    <section>
      <div className="flex items-baseline justify-between gap-4">
        <div>
          <h1 className="text-xl">Campaigns</h1>
          <p className="mt-1 text-sub text-muted">Point rules. A course meets one through its classes.</p>
        </div>
        <button
          type="button"
          onClick={() => {
            setCreating(true)
            setEditing(null)
          }}
          className="h-9 rounded-md bg-tealdeep px-4 text-sub font-medium text-surface"
        >
          New campaign
        </button>
      </div>

      <div role="group" aria-label="Filter by kind" className="mt-6 flex items-center gap-1">
        <Filter active={kind === ''} onClick={() => setKind('')}>
          All
        </Filter>
        {KINDS.map((k) => (
          <Filter key={k.value} active={kind === k.value} onClick={() => setKind(k.value)}>
            {k.label}
          </Filter>
        ))}
      </div>

      {awarding ? (
        <AwardCampaignSheet campaign={awarding} onClose={() => setAwarding(null)} />
      ) : null}

      {creating || editing ? (
        <CampaignForm
          campaign={editing}
          onDone={() => {
            setCreating(false)
            setEditing(null)
          }}
        />
      ) : null}

      <div className="mt-6 border-t border-line">
        {campaigns.data?.campaigns.map((campaign) => (
          <div key={campaign.campaign_id} className="flex items-center gap-4 border-b border-line py-3">
            <div className="min-w-0 flex-1">
              <p className="truncate text-base font-medium text-ink">{campaign.name}</p>
              <p className="mt-0.5 text-sub text-muted">
                {kindLabel(campaign.kind)}
                {campaign.code ? ` · ${campaign.code}` : ''}
              </p>
            </div>

            <p className="shrink-0 text-sub text-muted">
              <span className="num text-ink">{campaign.points}</span> points
            </p>

            <p className="w-28 shrink-0 text-right text-sub text-muted">
              {campaign.limit_per_student ? `Max ${campaign.limit_per_student}` : 'Unlimited'}
            </p>

            <p className="w-16 shrink-0 text-right text-sub text-muted">
              {campaign.is_active ? 'Active' : 'Off'}
            </p>

            {campaign.kind === 'attendance' ? (
              <span className="w-24 shrink-0 text-right text-sub text-muted">From a class</span>
            ) : (
              <button
                type="button"
                onClick={() => setAwarding(campaign)}
                className="h-9 shrink-0 rounded-md border border-line px-3 text-sub font-medium text-ink"
              >
                Give points
              </button>
            )}

            <button
              type="button"
              onClick={() => {
                setEditing(campaign)
                setCreating(false)
              }}
              className="shrink-0 text-sub text-muted hover:text-ink"
            >
              Edit
            </button>
          </div>
        ))}

        {campaigns.data && campaigns.data.campaigns.length === 0 ? (
          <p className="py-10 text-base text-ink">No campaigns of that kind yet.</p>
        ) : null}
      </div>
    </section>
  )
}

function CampaignForm({ campaign, onDone }: { campaign: Campaign | null; onDone: () => void }) {
  const queryClient = useQueryClient()
  const [name, setName] = useState(campaign?.name ?? '')
  const [code, setCode] = useState(campaign?.code ?? '')
  const [kind, setKind] = useState<CampaignKind>(campaign?.kind ?? 'attendance')
  const [points, setPoints] = useState(String(campaign?.points ?? 10))
  const [limit, setLimit] = useState(
    campaign?.limit_per_student ? String(campaign.limit_per_student) : '',
  )
  const [active, setActive] = useState(campaign?.is_active ?? true)
  const [error, setError] = useState<string | null>(null)
  const [fields, setFields] = useState<Record<string, string>>({})

  const save = useMutation({
    mutationFn: () => {
      const body: CampaignDraft = {
        code,
        name,
        kind,
        points: Number(points),
        limit_per_student: limit ? Number(limit) : null,
        is_active: active,
      }
      return campaign ? put(`/campaigns/${campaign.campaign_id}`, body) : post('/campaigns', body)
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['campaigns'] })
      onDone()
    },
    onError: (err) => {
      if (err instanceof ProblemError) {
        setFields(err.fields)
        setError(err.problem.detail)
        return
      }
      setError('The campaign could not be saved. Try again.')
    },
  })

  return (
    <form
      className="mt-6 rounded-lg border border-line bg-surface p-6"
      onSubmit={(event) => {
        event.preventDefault()
        setError(null)
        setFields({})
        save.mutate()
      }}
    >
      <h2 className="text-md font-semibold text-ink">{campaign ? 'Edit campaign' : 'New campaign'}</h2>

      <div className="mt-6 grid gap-5 md:grid-cols-2">
        <div className="md:col-span-2">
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
        <FormActions submitLabel={campaign ? 'Save campaign' : 'Create campaign'} busy={save.isPending} onCancel={onDone} />
      </div>
    </form>
  )
}

function Filter({ active, onClick, children }: { active: boolean; onClick: () => void; children: React.ReactNode }) {
  return (
    <button
      type="button"
      aria-pressed={active}
      onClick={onClick}
      className={[
        'inline-flex h-8 items-center rounded-md px-3 text-sub transition-colors duration-140',
        active ? 'bg-tealsoft text-tealdeep' : 'text-muted hover:text-ink',
      ].join(' ')}
    >
      {children}
    </button>
  )
}

function kindLabel(kind: CampaignKind): string {
  return KINDS.find((k) => k.value === kind)?.label ?? kind
}


// AwardCampaignSheet gives one campaign's points to named students. The amount
// is the campaign's: the sheet shows it and never asks for it, so a coordinator
// cannot award 5000 against a 10 point rule.
function AwardCampaignSheet({ campaign, onClose }: { campaign: Campaign; onClose: () => void }) {
  const [query, setQuery] = useState('')
  const [chosen, setChosen] = useState<Student[]>([])
  const [error, setError] = useState<string | null>(null)
  const [result, setResult] = useState<{ awarded: string[]; failed: BulkFailure[] } | null>(null)

  const search = useQuery({
    queryKey: qk.students(query),
    queryFn: () => api<{ students: Student[] }>(`/students?q=${encodeURIComponent(query)}`),
    enabled: query.trim().length >= 2,
    staleTime: 30_000,
  })

  const award = useMutation({
    mutationFn: () =>
      post<{ awarded: string[]; failed: BulkFailure[] }>(`/campaigns/${campaign.campaign_id}/awards`, {
        student_ids: chosen.map((student) => student.student_id),
      }),
    onSuccess: (data) => {
      setError(null)
      setResult(data)
      setChosen([])
    },
    onError: (err) => {
      setResult(null)
      setError(err instanceof ProblemError ? err.problem.detail : 'The award failed. Try again.')
    },
  })

  return (
    <div className="mt-6 rounded-lg border border-line bg-surface p-4">
      <div className="flex items-baseline gap-2">
        <p className="text-md font-semibold text-ink">{campaign.name}</p>
        <p className="num text-sub text-muted">{campaign.points} points each</p>
        <div className="flex-1" />
        <button type="button" onClick={onClose} className="text-sub text-muted">
          Close
        </button>
      </div>

      <label className="mt-4 block">
        <span className="mb-2 block text-sub font-medium text-ink">Find a student</span>
        <input
          type="search"
          placeholder="W-code, name or nickname"
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          className="h-10 w-full rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep"
        />
      </label>

      {search.data && query.trim().length >= 2 ? (
        <ul className="mt-2 max-h-56 overflow-y-auto">
          {search.data.students.map((student) => {
            const already = chosen.some((row) => row.student_id === student.student_id)
            return (
              <li key={student.student_id}>
                <button
                  type="button"
                  disabled={already}
                  onClick={() => setChosen((current) => [...current, student])}
                  className="flex w-full items-baseline gap-2 border-b border-line py-2 text-left disabled:opacity-40"
                >
                  <span className="min-w-0 flex-1 truncate text-base text-ink">{student.full_name}</span>
                  <span className="num shrink-0 text-sub text-muted">{student.wcode}</span>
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
                onClick={() =>
                  setChosen((current) => current.filter((row) => row.student_id !== student.student_id))
                }
                className="rounded-md bg-subtle px-2.5 py-1 text-sub text-ink"
              >
                {student.wcode} remove
              </button>
            </li>
          ))}
        </ul>
      ) : null}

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
                <li key={failure.id} className="num text-sub text-muted">
                  {failure.id.slice(0, 8)} {failure.code}: {failure.detail}
                </li>
              ))}
            </ul>
          ) : null}
        </div>
      ) : null}

      <button
        type="button"
        onClick={() => award.mutate()}
        disabled={chosen.length === 0 || award.isPending}
        className="mt-6 h-10 w-full rounded-md bg-tealdeep text-base font-medium text-surface disabled:opacity-40"
      >
        {award.isPending
          ? 'Awarding'
          : `Give ${campaign.points} points to ${chosen.length || 'nobody yet'}`}
      </button>
    </div>
  )
}

