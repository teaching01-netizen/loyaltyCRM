import { useRef, useState } from 'react'
import { uploadFile } from '../api/client'
import type { ImportResult, MediaUpload } from '../api/types'
import { snackbar } from '../snackbar'
import { Button } from './button'
import { BottomDialog } from './dialog'
import { ExportLink } from './link'
import { Field, TextInput } from './form'

// File controls shared by every import surface and image field: a template
// download, an import button that lands its per-row failures in a dialog,
// and an image picker that uploads and hands back the URL. One
// implementation, because five copies is how failure wording drifts.

// TemplateLink downloads the spreadsheet template for one import kind.
// A plain anchor works: same-origin GET, session cookie rides along.
export function TemplateLink({ kind, label = 'Template' }: { kind: string; label?: string }) {
  return <ExportLink href={`/api/v1/templates/${kind}`}>{label}</ExportLink>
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
  const inputRef = useRef<HTMLInputElement>(null)
  const [busy, setBusy] = useState(false)
  const [result, setResult] = useState<ImportResult | null>(null)

  async function onFile(file: File | undefined) {
    if (!file) return
    setBusy(true)
    try {
      const res = await uploadFile<ImportResult>(path, file)
      setResult(res)
      onDone?.()
    } catch {
      snackbar.show('That import could not be read. Check the file and try again.')
    } finally {
      setBusy(false)
      if (inputRef.current) inputRef.current.value = ''
    }
  }

  return (
    <>
      <input
        ref={inputRef}
        type="file"
        accept=".xlsx"
        className="hidden"
        aria-hidden="true"
        tabIndex={-1}
        onChange={(e) => void onFile(e.target.files?.[0])}
      />
      <Button variant="secondary" size="sm" pending={busy} pendingLabel="Importing…" onClick={() => inputRef.current?.click()}>
        {label}
      </Button>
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
            ? 'These rows changed nothing. Fix them and import again; rows that landed stay landed.'
            : 'Every row landed.'
        }
      >
        {result && result.enrolled !== undefined ? (
          <p className="mt-4 text-sub text-secondary">
            Enrolled {result.enrolled} · awarded {result.awarded ?? 0} · award refused {result.award_refused ?? 0}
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
              onDone?.()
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