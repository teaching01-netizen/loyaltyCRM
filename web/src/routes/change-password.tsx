import { useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { problemDetail } from '../shared/api/client'
import { changeStaffPassword, meQuery } from '../shared/api/ops/session'
import type { Me } from '../shared/api/types'
import { safeNextPath } from './login'
import { Button } from '../shared/ui/button'

// The forced password change (SEC-004). Reached when an initial password is
// still in place: the server restricts such a session to this form (plus
// signing out), and clears the restriction once the change succeeds.
export function ChangePasswordRoute() {
  const [params] = useSearchParams()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [confirm, setConfirm] = useState('')
  const [mismatch, setMismatch] = useState(false)

  const change = useMutation({
    mutationFn: () => changeStaffPassword(current, next),
    onSuccess: () => {
      setCurrent(''); setNext(''); setConfirm('')
      // The change succeeded, so this session no longer owes a password
      // change. Patch the cached session and refresh it in the background:
      // awaiting /auth/me here turned a completed change into a failed
      // mutation (and a stale redirect back to this form) when that
      // follow-up read hiccuped.
      queryClient.setQueryData<Me>(meQuery.queryKey, (old) =>
        old ? { ...old, must_change_password: false } : old,
      )
      void queryClient.invalidateQueries({ queryKey: meQuery.queryKey })
      navigate(safeNextPath(params.get('next') ?? '/account', window.location.origin), { replace: true })
    },
  })

  const error = change.error ? problemDetail(change.error, 'Could not verify the change. Check your connection and sign in again.') : null

  const field = (label: string, value: string, set: (v: string) => void, autoComplete: string) => (
    <label className="block">
      <span className="mb-2 block text-sub font-medium text-ink">{label}</span>
      <input
        type="password"
        required
        value={value}
        autoComplete={autoComplete}
        onChange={(event) => set(event.target.value)}
        className="h-11 md:h-10 w-full rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep focus:ring-2 focus:ring-tealdeep"
      />
    </label>
  )

  return (
    <section className="max-w-search">
      <h1 className="text-xl">Choose a new password</h1>
      <p className="mt-1 text-sub text-secondary">
        Use at least 10 characters. Avoid breached passwords, your name, email and the school or system name.
      </p>
      <form data-staff-dirty={Boolean(current || next || confirm)}
        className="mt-6 space-y-4"
        onSubmit={(event) => {
          event.preventDefault()
          if (next !== confirm) {
            setMismatch(true)
            return
          }
          setMismatch(false)
          change.mutate()
        }}
      >
        {field('Current password', current, setCurrent, 'current-password')}
        {field('New password', next, setNext, 'new-password')}
        {field('New password again', confirm, setConfirm, 'new-password')}
        {mismatch ? (
          <p role="alert" className="text-sub text-red">The two new passwords do not match.</p>
        ) : null}
        {error ? (
          <p role="alert" className="text-sub text-red">{error}</p>
        ) : null}
        <Button variant="primary" type="submit" pending={change.isPending} pendingLabel="Changing…">
          Change password
        </Button>
      </form>
    </section>
  )
}
