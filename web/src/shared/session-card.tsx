import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { formatPoints, formatTime } from './format'
import { QrScanner } from './ui/qr-scanner'
import { CameraIcon, CheckBadge, LivePill, PrimaryButton } from './ui/student'

// SessionCard is the one live/today class card, shared by Student Home
// (course name is the title) and the course detail page (an eyebrow says
// Happening now). Scan-only by design: it opens the camera and hands the
// token to the check-in page; it never posts a check-in itself.
export function SessionCard({
  eyebrow,
  title,
  sessionName,
  startsAt,
  points,
  status,
  checkedIn,
  pointsEarned,
}: {
  eyebrow?: string
  title?: string
  sessionName: string
  startsAt?: string
  points: number
  status: 'scheduled' | 'live' | 'closed' | 'cancelled'
  checkedIn: boolean
  pointsEarned: number
}) {
  const navigate = useNavigate()
  const [scanning, setScanning] = useState(false)
  return (
    <li className="rounded-2xl border border-line bg-surface p-4 shadow-card">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          {eyebrow ? (
            <p className="text-base font-semibold text-secondary">{eyebrow}</p>
          ) : title ? (
            <p className="line-clamp-2 text-md font-semibold text-ink">{title}</p>
          ) : null}
          <p className={(eyebrow || title ? 'mt-1 ' : '') + 'text-sub text-secondary'}>
            {sessionName}
            {startsAt ? ' \u00b7 ' + formatTime(startsAt) : ''}
          </p>
        </div>
        {status === 'live' ? <LivePill /> : null}
      </div>
      <div className="mt-3 flex items-center justify-between">
        <p className="text-sub text-secondary">
          <span>Earn</span> <span className="num font-medium text-ink">{points}</span>{' '}
          <span>points</span>
        </p>
        {checkedIn ? (
          <p className="num text-sub text-secondary">
            {pointsEarned > 0 ? '+' + formatPoints(pointsEarned) : ''}
          </p>
        ) : null}
      </div>
      <div className="mt-4">
        {checkedIn ? (
          <div className="flex items-center gap-2.5 rounded-xl bg-subtle px-4 py-3">
            <CheckBadge size={28} />
            <span className="text-base font-medium text-ink">Checked in</span>
          </div>
        ) : status === 'live' ? (
          <PrimaryButton type="button" onClick={() => setScanning(true)}>
            <CameraIcon />
            <span>Scan to check in</span>
          </PrimaryButton>
        ) : (
          <p className="rounded-xl bg-subtle px-4 py-3 text-center text-base text-secondary">
            Not open yet
          </p>
        )}
      </div>
      <QrScanner
        open={scanning}
        onClose={() => setScanning(false)}
        onScanned={(token) => {
          setScanning(false)
          navigate('/checkin/' + encodeURIComponent(token))
        }}
      />
    </li>
  )
}

