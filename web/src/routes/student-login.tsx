import { lazy, Suspense, useState } from 'react'
import { Navigate, useLocation, useNavigate, useSearchParams } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ProblemError } from '../shared/api/client'
import { signInStudent, useStudentEntry } from '../shared/api/ops/session'
import { isStudent401 } from '../shared/api/keys'
import { studentDestination } from '../shared/student-intent'
import { studentProblemCopy } from '../shared/student-copy'

import {
  BrandMark,
  ErrorBanner,
  Field,
  PhoneIcon,
  PrimaryButton,
  QrIcon,
  StudentShell,
  StudentNumberField,
} from '../shared/ui/student'

const QrScanner = lazy(() => import('../shared/ui/qr-scanner').then((m) => ({ default: m.QrScanner })))

// The student door and the front door: a number and a phone, which is the
// identity the school already holds -- no password to invent, reset or forget.
// Scanning a code stays available underneath for a student without a
// registered phone who is standing in a live class.
export function StudentLoginRoute() {
  const navigate = useNavigate()
  const [params] = useSearchParams()
  const destination = studentDestination(params)
  const location = useLocation()
  const expired = location.state?.studentExpired === true
  const session = useStudentEntry(!expired)
  const queryClient = useQueryClient()
  const [digits, setDigits] = useState('')
  const [phone, setPhone] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [scanning, setScanning] = useState(false)

  const signIn = useMutation({
    networkMode: 'always',
    mutationFn: () =>
      signInStudent('W' + digits, phone.replace(/[- ()]/g, ''), queryClient),
    onSuccess: () => {
      setError(null)
      navigate(destination, { replace: true })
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
              : isStudent401(err) || code === 'VALIDATION'
                ? 'Student number or phone does not match'
                : 'Couldn’t sign in. Check your connection and try again.',
      )
    },
  })

  const ready = /^[0-9]{6}$/.test(digits) && /^[0-9]{10}$/.test(phone.replace(/[- ()]/g, ''))
  if (!expired && (session.isPending || session.isFetching)) return (
    <StudentShell><p role="status">Checking student sign-in…</p></StudentShell>
  )
  if (!expired && session.isSuccess) return <Navigate to={destination} replace />
  const to = destination.includes('/courses/') ? 'your course' : destination.includes('/bag') ? 'your bag'
    : destination.includes('?reward=') ? 'the reward you chose' : destination.includes('/rewards') ? 'rewards' : 'your classes'

  return (
    <StudentShell>
      <div className="student-login mx-auto w-full max-w-pocket">
        <BrandMark />

        <h1 className="mt-10 text-2xl font-semibold leading-snug tracking-tight text-ink">
          Student sign in
        </h1>
        <p className="mt-2.5 text-md leading-relaxed text-body">
          {expired && 'Sign in again to continue. '}Use your registered phone to protect your points and open {to}.
          Signing in won’t spend points.
        </p>

        {session.isError && !isStudent401(session.error) && (
          <div className="mt-3">
            <ErrorBanner message={studentProblemCopy(session.error, 'Couldn’t check your session. Try again or sign in below.')} />
            <button className="min-h-touch text-tealdeep" onClick={() => void session.refetch()}>Try again</button>
          </div>
        )}
        <form
          className="mt-8 space-y-5"
          onSubmit={(event) => {
            event.preventDefault()
            if (ready && !signIn.isPending) signIn.mutate()
          }}
        >
          <StudentNumberField id="student-wcode" digits={digits} login onDigits={value => { setDigits(value); setError(null) }} />
          <Field
            id="student-phone"
            label="Phone number"
            name="phone"
            inputMode="numeric"
            autoComplete="tel"
            required
            placeholder="08X-XXX-XXXX"
            value={phone}
            onChange={(event) => { setPhone(event.target.value); setError(null) }}
            helper="Enter 10 digits: your phone or your parent’s registered phone."
            left={<PhoneIcon />}
          />

          {error ? <ErrorBanner message={error} /> : null}

          <PrimaryButton type="submit" disabled={!ready} pending={signIn.isPending} pendingLabel="Signing in…">
            <span>Sign in</span>
          </PrimaryButton>

          <p className="text-center text-base text-secondary">
            On a shared phone? Sign out when you finish.
          </p>
        </form>

        <div className="mt-8 border-t border-line pt-3 text-center">
          <button
            type="button"
            className="inline-flex min-h-touch items-center gap-2 text-base font-semibold text-tealdeep"
            onClick={() => setScanning(true)}
          >
            <QrIcon />
            Check in without a phone number
          </button>
          <p className="mt-2 text-base text-secondary">Need help signing in? Ask at the office.</p>
        </div>
      </div>

      {scanning && (
        <Suspense fallback={<p role="status">Opening scanner…</p>}>
          <QrScanner
            open
            onClose={() => setScanning(false)}
            onScanned={(token) => {
              setScanning(false)
              navigate('/checkin/' + encodeURIComponent(token))
            }}
          />
        </Suspense>
      )}
    </StudentShell>
  )
}
