import { useState } from 'react'
import { Navigate, Link, useNavigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { meQuery } from '../shared/api/ops/session'
import { QrScanner } from '../shared/ui/qr-scanner'
import { LandingSpot, QrIcon, Skeleton, StudentShell, WarwickLogo } from '../shared/ui/student'

// The front door. A student standing in a corridor with a phone is the person
// this product is for, so the front door is theirs and it says one thing: scan
// the code the teacher has open. The scanner opens in-app (the camera stays
// here; the token page decides what the code means), so nobody has to leave
// for a camera app and come back. Staff sign-in is one quiet line at the
// bottom, because a teacher knows they are a teacher and a student should not
// read the word "staff" before they know where to go.
export function LandingRoute() {
  const me = useQuery({ ...meQuery, retry: false })
  const navigate = useNavigate()
  const [scanning, setScanning] = useState(false)

  if (me.isPending) {
    return (
      <StudentShell>
        <Skeleton className="mt-8 h-7 w-48" />
        <Skeleton className="mt-3 h-5 w-64" />
        <Skeleton className="mt-10 h-pocket-control w-full rounded-xl" />
      </StudentShell>
    )
  }

  if (me.data) {
    return <Navigate to="/courses" replace />
  }

  return (
    <StudentShell>
      <div className="flex-1">
        <div className="rounded-3xl bg-rail px-6 py-8">
          <WarwickLogo className="h-12 w-auto [filter:brightness(0)_invert(1)]" />
          <h1 className="mt-8 text-2xl font-semibold leading-snug tracking-tight text-surface">
            Check in to today's class
          </h1>
          <p className="mt-3 text-md leading-relaxed text-surface/80">
            Scan the code your teacher has open in class to check in
          </p>
        </div>

        <div className="mt-8 flex justify-center">
          <LandingSpot className="h-36 w-auto" />
        </div>

        <button
          type="button"
          onClick={() => setScanning(true)}
          className="mt-8 flex h-pocket-control w-full items-center justify-center gap-2 rounded-xl bg-tealdeep text-base font-medium text-surface shadow-control transition-[background-color,transform,opacity] duration-140 hover:bg-tealdark active:scale-[0.98]"
        >
          <QrIcon />
          <span>Scan a QR code</span>
        </button>
        <Link
          to="/student/login"
          className="mt-3 flex h-pocket-control items-center justify-center rounded-xl border border-line bg-surface text-base font-medium text-ink transition-colors duration-140 hover:border-muted"
        >
          Have a student number? Sign in
        </Link>
        <p className="mt-5 text-center text-base leading-relaxed text-secondary">
          No code? Ask your teacher — every class has its own code
        </p>
      </div>

      <div className="mt-10 border-t border-line pt-5">
        <p className="text-center text-sub text-secondary">
          <span>Teachers and staff</span> ·{' '}
          <Link to="/login" className="font-medium text-secondary underline-offset-4 transition-colors hover:text-ink hover:underline">
            <span>Sign in</span>
          </Link>
        </p>
      </div>

      <QrScanner
        open={scanning}
        onClose={() => setScanning(false)}
        onScanned={(token) => {
          setScanning(false)
          navigate('/checkin/' + encodeURIComponent(token))
        }}
      />
    </StudentShell>
  )
}
