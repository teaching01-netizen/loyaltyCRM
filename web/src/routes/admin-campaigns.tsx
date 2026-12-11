import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { problemDetail } from '../shared/api/client'
import { awardCampaignPoints, createCampaign, listCampaigns, updateCampaign } from '../shared/api/ops/campaigns'
import { searchStudents } from '../shared/api/ops/students'
import { qk } from '../shared/api/keys'
import type { BulkFailure, Campaign, CampaignDraft, CampaignKind, Student } from '../shared/api/types'
import { Checkbox, Field, FormActions, FormError, Select, TextInput, useEntityForm } from '../shared/ui/form'
import { Button } from '../shared/ui/button'
import { Segmented } from '../shared/ui/segmented'
import { ImportButton, TemplateLink } from '../shared/ui/file-controls'

const KINDS: { value: CampaignKind; label: string; hint: string }[] = [
  { value: 'attendance', label: 'Attendance', hint: 'Earned by scanning into a class' },
  { value: 'enrollment', label: 'Enrolment', hint: 'Earned by joining a course' },
  { value: 'normal', label: 'Normal', hint: 'Awarded by hand' },
  { value: 'specify_course', label: 'Specific course', hint: 'Awarded inside one course' },
]

// Campaigns is the admin table. A campaign is a rule, not a screen, so this is
// the only page that shows one on its own.
export function AdminCampaignsRoute() {
  const queryClient = useQueryClient()
  const [editing, setEditing] = useState<Campaign | null>(null)
  const [awarding, setAwarding] = useState<Campaign | null>(null)
  const [creating, setCreating] = useState(false)
  const [kind, setKind] = useState('')

  const campaigns = useQuery({
    queryKey: qk.campaigns(kind),
    queryFn: () => listCampaigns(kind),
  })

  return (
    <section>
      <div className="flex items-baseline justify-between gap-4">
        <div>
          <h1 className="text-xl">Campaigns</h1>
          <p className="mt-1 text-sub text-secondary">Point rules. A course meets one through its classes.</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <TemplateLink kind="campaigns" />
          <ImportButton path="/imports/campaigns" onDone={() => void queryClient.invalidateQueries({ queryKey: qk.campaignsPrefix() })} />
          <Button
            size="sm"
            onClick={() => {
              setCreating(true)
              setEditing(null)
            }}
          >
            New campaign
          </Button>
        </div>
      </div>

      <Segmented
        label="Filter by kind"
        value={kind}
        options={[
          { value: '', label: 'All' },
          ...KINDS.map((k) => ({ value: k.value, label: k.label })),
        ]}
        onChange={setKind}
        className="mt-6"
      />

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
              <p className="mt-0.5 text-sub text-secondary">
                {kindLabel(campaign.kind)}
                {campaign.code ? ` · ${campaign.code}` : ''}
              </p>
            </div>

            <p className="shrink-0 text-sub text-secondary">
              <span className="num text-ink">{campaign.points}</span> points
            </p>

            <p className="w-28 shrink-0 text-right text-sub text-secondary">
              {campaign.limit_per_student ? `Max ${campaign.limit_per_student}` : 'Unlimited'}
            </p>

            <p className="w-16 shrink-0 text-right text-sub text-secondary">
              {campaign.is_active ? 'Active' : 'Off'}
            </p>

            {campaign.kind === 'attendance' ? (
              <span className="w-24 shrink-0 text-right text-sub text-secondary">From a class</span>
            ) : (
              <Button variant="secondary" size="sm" className="shrink-0" onClick={() => setAwarding(campaign)}>
                Give points
              </Button>
            )}

            <Button
              variant="secondary"
              size="xs"
              className="shrink-0"
              onClick={() => {
                setEditing(campaign)
                setCreating(false)
              }}
            >
              Edit
            </Button>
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

  const { error, fields, submit, pending } = useEntityForm({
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
      onDone()
    },
  })

  return (
    <form
      className="mt-6 rounded-lg border border-line bg-surface p-6"
      onSubmit={submit}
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
        <FormActions submitLabel={campaign ? 'Save campaign' : 'Create campaign'} busy={pending} onCancel={onDone} />
      </div>
    </form>
  )
}

function kindLabel(kind: CampaignKind): string {
  return KINDS.find((k) => k.value === kind)?.label ?? kind
}


// AwardCampaignSheet gives one campaign's points to named students. The amount
// is the campaign's: the sheet shows it and never asks for it, so a coordinator
// cannot award 5000 against a 10 point rule.
function AwardCampaignSheet({ campaign, onClose }: { campaign: Campaign; onClose: () => void }) {
  const awardImportPath = '/imports/campaign-awards?campaign_id=' + campaign.campaign_id
  const [query, setQuery] = useState('')
  const [chosen, setChosen] = useState<Student[]>([])
  const [error, setError] = useState<string | null>(null)
  const [result, setResult] = useState<{ awarded: string[]; failed: BulkFailure[] } | null>(null)

  const search = useQuery({
    queryKey: qk.students(query),
    queryFn: () => searchStudents(query),
    enabled: query.trim().length >= 2,
    staleTime: 30_000,
  })

  const award = useMutation({
    mutationFn: () =>
awardCampaignPoints(campaign.campaign_id, chosen.map((student) => student.student_id)),
    onSuccess: (data) => {
      setError(null)
      setResult(data)
      setChosen([])
    },
    onError: (err) => {
      setResult(null)
      setError(problemDetail(err, 'The award failed. Try again.'))
    },
  })

  return (
    <div className="mt-6 rounded-lg border border-line bg-surface p-4">
      <div className="flex items-baseline gap-2">
        <p className="text-md font-semibold text-ink">{campaign.name}</p>
        <p className="num text-sub text-secondary">{campaign.points} points each</p>
        <div className="flex-1" />
        <Button variant="secondary" size="xs" onClick={onClose}>
          Close
        </Button>
      </div>

      <div className="mt-4 flex flex-wrap gap-2">
        <TemplateLink kind="campaign-awards" />
        <ImportButton path={awardImportPath} label="Import W-codes" />
      </div>
      <label className="mt-4 block">
        <span className="mb-2 block text-sub font-medium text-ink">Find a student</span>
        <input
          type="search"
          placeholder="W-code, name or nickname"
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          className="h-11 md:h-10 w-full rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep focus:ring-2 focus:ring-tealdeep"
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
                onClick={() =>
                  setChosen((current) => current.filter((row) => row.student_id !== student.student_id))
                }
                className="inline-flex min-h-11 md:min-h-8 items-center rounded-pill border border-line bg-subtle px-3 text-sub text-ink"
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
                <li key={failure.id} className="num text-sub text-secondary">
                  {failure.id.slice(0, 8)} {failure.code}: {failure.detail}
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
        onClick={() => award.mutate()}
      >
        Give {campaign.points} points to {chosen.length || 'nobody yet'}
      </Button>
    </div>
  )
}

