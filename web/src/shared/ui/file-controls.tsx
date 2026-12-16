import { useMemo, useRef, useState } from 'react'
import { problemDetail, uploadFile } from '../api/client'
import type { ImportResult, MediaUpload } from '../api/types'
import { useMutation } from '@tanstack/react-query'
import { Button } from './button'
import { BottomDialog } from './dialog'
import { ExportLink } from './link'
import { Field, TextInput } from './form'
import { newOperationId } from '../operation-id'

// File controls shared by every import surface and image field: a template
// download, an import button that lands its per-row failures in a dialog,
// and an image picker that uploads and hands back the URL. One
// implementation, because five copies is how failure wording drifts.

// TemplateLink downloads the spreadsheet template for one import kind.
// A plain anchor works: same-origin GET, session cookie rides along.
export function TemplateLink({ kind, label = 'Template' }: { kind: string; label?: string }) {
  return <ExportLink href={`/api/v1/templates/${kind}`}>{label}</ExportLink>
}

// Template imports require headers. Preset adjustments also accept a bare
// list of codes, including a student in the first row.
function reviewSheet(rows: string[][], preset: boolean) {
  const first = rows[0] ?? []
  const header = !preset || /^(w-code|student id)$/i.test(first[0]?.trim() ?? '')
  const columns = header ? first : ['W-code']
  const code = preset ? 0 : columns.map(c => c.trim().toLowerCase()).lastIndexOf('wcode')
  const seen = new Map<string, number>()
  const records = rows.slice(header ? 1 : 0).map((cells, index) => {
    const number = index + (header ? 2 : 1)
    const value = cells[code]?.trim().toUpperCase()
    const repeated = value && seen.get(value)
    if (value && !repeated) seen.set(value, number)
    const issue = repeated ? `Same W-code as row ${repeated}`
      : code >= 0 && !value ? 'Missing W-code' : ''
    return { cells, number, issue }
  })
  return { columns, records, issues: records.filter(row => row.issue) }
}

export function SheetPicker({ path, label, consequence, apply, inputLabel }: {
  path: string
  label: string
  consequence: string
  inputLabel?: string
  apply: (file: File, digest: string) => Promise<void>
}) {
  const input = useRef<HTMLInputElement>(null)
  const preview = useMutation({
    mutationFn: async (file: File) => {
      const result = await uploadFile<{rows: string[][]; digest: string}>(path + (path.includes('?') ? '&' : '?') + 'preview=1', file)
      if (!result.digest || !result.rows?.length) throw new Error()
      return { file, rows: result.rows, path, digest: result.digest }
    },
  })
  const [page, setPage] = useState(0)
  const data = preview.data
  const [issuesOnly, setIssuesOnly] = useState(false)
  const review = useMemo(() => reviewSheet(data?.rows ?? [], path.startsWith('/points/')), [data, path])
  const visible = issuesOnly ? review.issues : review.records
  return <>
    <input ref={input} type="file" accept=".xlsx" className="hidden" aria-label={inputLabel ?? label}
      onChange={e => {
        const file = e.target.files?.[0]
        e.target.value = ''
        if (file) { setPage(0); setIssuesOnly(false); preview.mutate(file) }
      }} />
    <Button variant="secondary" size="sm" pending={preview.isPending} pendingLabel="Reading…" onClick={() => input.current?.click()}>{label}</Button>
    {preview.isError && <p role="alert">{problemDetail(preview.error, 'Could not read this spreadsheet. Check the file and try again.')}</p>}
    {data && data.path === path && <BottomDialog open title={`Review ${data.file.name}`}
      description={consequence + ' Student matches and business rules are checked on apply. Successful rows remain saved if others fail.'}
      onOpenChange={open => { if (!open) preview.reset() }}>
      <div className="my-3 flex flex-wrap items-center justify-between gap-2">
        <strong>{review.records.length} {review.records.length === 1 ? 'row' : 'rows'} in file</strong>
        {review.issues.length > 0 && <Button variant="secondary" size="sm" aria-pressed={issuesOnly}
          onClick={() => { setPage(0); setIssuesOnly(!issuesOnly) }}>
          {issuesOnly ? 'Show all rows' : `Review flagged rows (${review.issues.length})`}
        </Button>}
      </div>
      {!review.records.length ? <p role="alert">Only column headings found. Add rows and choose the file again.</p> : <>
        <div key={page + '-' + issuesOnly} className="max-h-64 overflow-auto" tabIndex={0} role="region" aria-label="Spreadsheet preview">
          <table className="w-full text-left text-sub">
            <thead className="sticky top-0 bg-subtle"><tr><th scope="col" className="pr-3">Row</th>
              {review.issues.length > 0 && <th scope="col">Issue</th>}
              {review.columns.map((cell,j) => <th scope="col" className="whitespace-nowrap px-3 py-2" key={j}>{cell.replaceAll('_', ' ')}</th>)}
            </tr></thead>
            <tbody>{visible.slice(page * 50, page * 50 + 50).map(({cells, number, issue}) => (
              <tr key={number} className="border-b border-line"><th scope="row" className="pr-3">{number}</th>
                {review.issues.length > 0 && <td className="whitespace-nowrap text-red">{issue}</td>}
                {cells.map((cell,j) => <td className="whitespace-pre px-3 py-1 font-mono" key={j}>{cell}</td>)}</tr>
            ))}</tbody>
          </table>
        </div>
        {visible.length > 50 && <p role="status">Page {page+1} of {Math.ceil(visible.length/50)}</p>}
        {page > 0 && <Button variant="quiet" onClick={() => setPage(page-1)}>Previous</Button>}
        {(page+1)*50 < visible.length && <Button variant="secondary" onClick={() => setPage(page+1)}>Next</Button>}
      </>}
      {review.issues.length > 0 && <p className="mt-3 text-sub">Applying sends the entire file, including flagged rows.</p>}
      <div className="mt-4 flex gap-3">
        <Button variant="secondary" onClick={() => preview.reset()}>Cancel</Button>
        <Button disabled={!review.records.length} onClick={() => { preview.reset(); void apply(data.file, data.digest) }}>Apply import</Button>
      </div>
    </BottomDialog>}
  </>
}

export function ImportButton({
  path,
  label = 'Import',
  onDone,
}: {
  path: string
  label?: string
  onDone?: () => void
}) {
  const [failure, setFailure] = useState('')
  const [busy, setBusy] = useState(false)
  const [result, setResult] = useState<ImportResult | null>(null)

  async function onFile(file: File, digest: string) {
    if (!file) return
    setBusy(true)
    try {
      setFailure('')
      const key = `staff-import:${path}:${digest}`
      let op: string
      try {
        op = sessionStorage.getItem(key) || newOperationId()
        sessionStorage.setItem(key, op)
      } catch {
        setFailure('Import not started. Allow session storage so a retry cannot repeat this import.')
        return
      }
      const res = await uploadFile<ImportResult>(path + (path.includes('?') ? '&' : '?') + 'operation_id=' + op, file)
      if (!res.failures.length || !path.startsWith('/imports/campaign-awards')) {
        try { sessionStorage.removeItem(key) }
        catch { setFailure('Import finished. The retry key could not be cleared. Check the records before starting a new import.') }
      }
      setResult(res)
      onDone?.()
    } catch (err) {
      setFailure(problemDetail(err, 'Import outcome unknown. Check the records before retrying this file.'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      {busy ? <p role="status">Importing…</p> : <SheetPicker path={path} label={label} apply={onFile}
        consequence={path.startsWith('/imports/campaign-awards') ? 'Award campaign points to these students.' : 'Import ' + path.split('?')[0]?.split('/').pop() + '.'} />}
      {failure && <p role="alert">{failure}</p>}
      <BottomDialog
        open={result !== null}
        onOpenChange={(open) => {
          if (!open) setResult(null)
        }}
        title={
          result
            ? `Imported ${result.succeeded} of ${result.total} rows`
            : ''
        }
        description={
          result && result.failures.length > 0
            ? 'Review these rows. Import only the records that still need changes.'
            : 'All rows imported.'
        }
      >
        {result && (result.kind === 'enrollments' || result.enrolled !== undefined) ? (
          <p className="mt-4 text-sub text-secondary">
            Enrolled {result.enrolled ?? 0} · awarded {result.awarded ?? 0} · already paid {result.already_paid ?? 0} · award refused {result.award_refused ?? 0} · no campaign {result.no_campaign ?? 0}
          </p>
        ) : null}
        {result && result.failures.length > 0 ? (
          <ul className="mt-4 max-h-64 list-none space-y-2 overflow-y-auto">
            {result.failures.map((f) => (
              <li key={f.row} className="text-sub text-body">
                <span className="font-medium text-ink">Row {f.row}:</span> {f.message}
              </li>
            ))}
          </ul>
        ) : null}
        <div className="mt-5 flex justify-end">
          <Button
            onClick={() => {
              setResult(null)
            }}
          >
            Done
          </Button>
        </div>
      </BottomDialog>
    </>
  )
}

// ImageUploadField is the course/reward image picker: the URL field stays
// (a link is still a fine image source), and Upload replaces it with a
// stored file. The returned value is the media URL the API serves.
export function ImageUploadField({
  label,
  value,
  onChange,
  helper,
}: {
  label: string
  value: string
  onChange: (url: string) => void
  helper?: string
}) {
  const inputRef = useRef<HTMLInputElement>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function onFile(file: File | undefined) {
    if (!file) return
    setBusy(true)
    setError('')
    try {
      const res = await uploadFile<MediaUpload>('/media', file)
      onChange(res.url)
    } catch (e) {
      setError(e instanceof Error ? e.message : 'That image could not be uploaded.')
    } finally {
      setBusy(false)
      if (inputRef.current) inputRef.current.value = ''
    }
  }

  return (
    <Field label={label} helper={helper} error={error || undefined}>
      {(id, invalid) => (
        <div className="flex items-start gap-3">
          <TextInput
            id={id}
            invalid={invalid}
            value={value}
            placeholder="Image link, or upload below"
            onChange={(e) => onChange(e.target.value)}
            className="min-w-0 flex-1"
          />
          <input
            ref={inputRef}
            type="file"
            accept="image/png,image/jpeg"
            className="hidden"
            aria-hidden="true"
            tabIndex={-1}
            onChange={(e) => void onFile(e.target.files?.[0])}
          />
          <Button variant="secondary" size="sm" pending={busy} pendingLabel="Uploading…" onClick={() => inputRef.current?.click()}>
            Upload
          </Button>
        </div>
      )}
    </Field>
  )
}