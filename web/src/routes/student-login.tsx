import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ProblemError } from '../shared/api/client'
import { signInStudent } from '../shared/api/ops/session'
import { beginStudentSession } from '../shared/api/keys'

import {
  BackIcon,
  BrandMark,
  ErrorBanner,
  Field,
  PhoneIcon,
  PrimaryButton,
  QrIcon,
  StudentShell,
  UserIcon,
} from '../shared/ui/student'

// The student door. A number and a phone, which is the identity the school
// already holds: no password to invent, reset or forget.
//
// It is the second door, not a replacement: scanning a code stays the visit a
// student makes in a corridor, and this is the one they make at home.
export function StudentLoginRoute() {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [wcode, setWcode] = useState('')
  const [phone, setPhone] = useState('')
  const [error, setError] = useState<string | null>(null)

  const signIn = useMutation({
    mutationFn: () =>
signInStudent(wcode.trim().toUpperCase(), phone.replace(/[^0-9]/g, '')),
    onSuccess: () => {
      setError(null)
      // Session transition on this client: purge the previous student's
      // generation before the pocket mounts under the new one.
      beginStudentSession(queryClient)
      navigate('/student', { replace: true })
    },
    onError: (err) => {
      // One message for a wrong number and a wrong phone, because two would
      // let a stranger learn which number exists by the answer they get.
      const code = err instanceof ProblemError ? err.problem.code : ''
      setError(
        code === 'RATE_LIMITED'
          ? 'Too many attempts. Wait a moment and try again'
          : code === 'ACCOUNT_EXPIRED'
            ? 'This student account has expired. Ask at the office'
            : code === 'STUDENT_TERMINATED'
              ? 'Your account is closed. Ask at the office'
              : "Student number or phone does not match",
      )
    },
  })

  const ready = wcode.trim().length >= 7 && phone.replace(/[^0-9]/g, '').length === 10

  return (
    <StudentShell>
      <div className="flex-1 pt-2">
        <div className="flex items-center justify-between">
          <BrandMark />
          <Link to="/" className="flex min-h-touch items-center gap-1 rounded-md text-base text-secondary transition-colors hover:text-ink">
            <BackIcon />
            <span>Back</span>
          </Link>
        </div>

        <h1 className="mt-10 text-2xl font-semibold leading-snug tracking-tight text-ink">
          Sign in
        </h1>
        <p className="mt-2.5 text-md leading-relaxed text-body">
          Use the student number and phone registered with the school
        </p>

        <form
          className="mt-8 space-y-5"
          onSubmit={(event) => {
            event.preventDefault()
            if (ready && !signIn.isPending) signIn.mutate()
          }}
        >
          <Field
            id="student-wcode"
            label="Student number"
            name="wcode"
            inputMode="text"
            autoCapitalize="characters"
            autoComplete="username"
            spellCheck={false}
            required
            placeholder="W000000"
            value={wcode}
            onChange={(event) => setWcode(event.target.value.toUpperCase())}
            left={<UserIcon />}
          />
          <Field
            id="student-phone"
            label="Phone number"
            name="phone"
            inputMode="numeric"
            autoComplete="tel"
            required
            placeholder="08X-XXX-XXXX"
            value={phone}
            onChange={(event) => setPhone(event.target.value)}
            helper="The student or parent phone the school has on file"
            left={<PhoneIcon />}
          />

          {error ? <ErrorBanner message={error} /> : null}

          <PrimaryButton type="submit" disabled={!ready} pending={signIn.isPending} pendingLabel="Signing in…">
            <span>Sign in</span>
          </PrimaryButton>

          <p className="flex items-start gap-2 rounded-lg bg-subtle px-3.5 py-3 text-base leading-relaxed text-secondary">
            <svg aria-hidden="true" width="16" height="16" viewBox="0 0 16 16" className="mt-0.5 shrink-0" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round">
              <circle cx="8" cy="8" r="6.5" />
              <path d="M8 7.2v3.3M8 4.9v.01" />
            </svg>
            Sign in once — this device will remember you, so you won't need to type it again
          </p>
        </form>

        <p className="mt-6 text-base leading-relaxed text-secondary">
          Forgot your phone, or your account isn't linked yet? Ask at the office
        </p>
      </div>

      <div className="mt-10 border-t border-line pt-5">
        <Link
          to="/"
          className="flex h-pocket-control items-center justify-center gap-2 rounded-xl border border-line bg-surface text-base font-medium text-ink transition-colors duration-140 hover:border-muted"
        >
          <QrIcon />
          <span>Scan to check in</span>
        </Link>
      </div>
    </StudentShell>
  )
}
