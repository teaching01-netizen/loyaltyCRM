import '../styles/student-entry.css'
import { lazy, Suspense, useState } from 'react'
import { Navigate, Link, useNavigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { isStudent401 } from '../shared/api/keys'
import { meQuery, useStudentEntry } from '../shared/api/ops/session'
import { LandingSpot, PrimaryButton, QrIcon, Skeleton, StudentShell, WarwickLogo } from '../shared/ui/student'

const QrScanner = lazy(() => import('../shared/ui/qr-scanner').then(m => ({ default: m.QrScanner })))

// The front door. A student standing in a corridor with a phone is the person
// this product is for, so the front door is theirs and it says one thing: scan
// the code the teacher has open. The scanner opens in-app (the camera stays
// here; the token page decides what the code means), so nobody has to leave
// for a camera app and come back. Staff sign-in is one quiet line at the
// bottom, because a teacher knows they are a teacher and a student should not
// read the word "staff" before they know where to go.
export function LandingRoute() {
  const me = useQuery({ ...meQuery, retry: false, networkMode: 'always' })
  const student = useStudentEntry(!me.data)
  const navigate = useNavigate()
  const [scanning, setScanning] = useState(false)

  if (me.data) return <Navigate to="/courses" replace />

  if (me.isPending || student.isPending || student.isFetching) {
    return (
      <StudentShell>
        <p role="status">Checking sign-in…</p>
        <Skeleton className="mt-8 h-7 w-48" />
        <Skeleton className="mt-3 h-5 w-64" />
        <Skeleton className="mt-10 h-pocket-control w-full rounded-xl" />
      </StudentShell>
    )
  }

  if (student.isSuccess) return <Navigate to="/student" replace />

  return (
    <StudentShell entry>
      <header className="entry-header">
        <WarwickLogo className="h-9 w-auto" />
      </header>

      <div className="entry-content">
        <LandingSpot />
        <div className="entry-actions">
          <h1>Class check-in</h1>
          <p>Scan your teacher’s QR code to check in. No sign-in needed.</p>
          <PrimaryButton type="button" onClick={() => setScanning(true)}>
            <QrIcon />
            Scan a QR code
          </PrimaryButton>
          {student.isError && !isStudent401(student.error) && (
            <p role="alert">Couldn’t check student sign-in. <button className="min-h-touch text-tealdeep" onClick={() => void student.refetch()}>Try again</button></p>
          )}
          <Link to="/student/login" className="student-secondary">Student sign in</Link>
        </div>
      </div>

      <footer className="entry-footer">
        <Link to="/login">
          Staff sign in
          <svg aria-hidden="true" width="15" height="15" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round">
            <path d="M4 12l8-8M4 4h8v8"/>
          </svg>
        </Link>
      </footer>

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
