import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { formatTime, formatPoints } from './format'
import { QrScanner } from './ui/qr-scanner'
import { PrimaryButton, QrIcon } from './ui/student'

export function ScanButton({ sessionId }: { sessionId?: number }) {
  const navigate = useNavigate()
  const [scanning, setScanning] = useState(false)
  return (
    <>
      {sessionId === undefined ? (
        <button type="button" className="student-scan" onClick={() => setScanning(true)}>
          <QrIcon /> Scan a class QR
        </button>
      ) : (
        <PrimaryButton type="button" onClick={() => setScanning(true)}>
          <QrIcon /> <span>Scan to check in</span>
        </PrimaryButton>
      )}
      <QrScanner open={scanning} onClose={() => setScanning(false)} onScanned={token => {
        setScanning(false)
        const scope = sessionId === undefined ? '' : '?session=' + sessionId
        navigate('/checkin/' + encodeURIComponent(token) + scope)
      }} />
    </>
  )
}

type Meeting = {
  session_id: number
  session_name: string
  starts_at?: string
  points: number
  checked_in: boolean
  points_earned?: number
}

export function useClassChoice(openCount: number) {
  const [selected, select] = useState<number | null>(null)
  return openCount > 1 ? { selected, select } : null
}

// Only live meetings reach this card. A receipt takes precedence over availability.
export function SessionCard({ row, choice, courseName }: {
  row: Meeting
  choice: ReturnType<typeof useClassChoice>
  courseName: string
}) {
  const selected = choice?.selected === row.session_id
  return (
    <li className="student-meeting rounded-2xl border border-line bg-surface p-4">
      <div role="status" aria-atomic="true">
        {row.checked_in ? (
          <h3 className="meeting-receipt flex items-center gap-2 text-lg">
            <svg aria-hidden="true" width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
              <circle cx="12" cy="12" r="10" /><path d="m7 12 3 3 7-7" />
            </svg>
            Checked in
          </h3>
        ) : (
          <div className="flex flex-wrap items-baseline justify-between gap-x-2">
            <h3 className="text-md text-tealdeep">Check-in open</h3>
            <span className="text-sub text-secondary">
              {row.points > 0 ? 'Up to ' + formatPoints(row.points) + ' points' : 'Attendance only'}
            </span>
          </div>
        )}
        <p className="mt-1 text-base text-ink">
          {row.session_name}{row.starts_at && ' · ' + formatTime(row.starts_at)}
          {row.checked_in && <span className="text-secondary"> · Class live</span>}
        </p>
        {row.checked_in && (
          <p className="mt-2 text-sub text-secondary">
            {row.points_earned === undefined ? 'View class details for points' : formatPoints(row.points_earned) + ' points earned'}
          </p>
        )}
      </div>
      {!row.checked_in && (
        <div className="mt-3">
          {choice && (
            <button type="button" className="student-secondary w-full" aria-expanded={selected}
              aria-label={(selected ? 'Change class' : 'Select class') + ' · ' + courseName + ' · ' + row.session_name + (row.starts_at ? ' · ' + formatTime(row.starts_at) : '')}
              onClick={() => choice.select(selected ? null : row.session_id)}>
              {selected ? 'Change class' : 'Select class'}
            </button>
          )}
          {(!choice || selected) && (
            <div className={choice ? 'meeting-reveal mt-2' : undefined}>
              <ScanButton sessionId={row.session_id} />
            </div>
          )}
        </div>
      )}
    </li>
  )
}
