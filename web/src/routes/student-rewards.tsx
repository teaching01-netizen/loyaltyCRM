import { useEffect, useState } from 'react'
import { formatPoints } from '../shared/format'
import { useStudentHome } from '../shared/student-home'
import { RewardsPanel } from '../shared/student-panels'
import { Skeleton, StudentShell, StudentTabs } from '../shared/ui/student'

// A signed-in student's rewards, reachable from their own home rather than only
// from a code a teacher happened to be projecting.
export function StudentRewardsRoute() {
  const home = useStudentHome()
  const [balance, setBalance] = useState<number | null>(null)

  useEffect(() => {
    if (balance === null && home.data) {
      setBalance(home.data.student.balance)
    }
  }, [balance, home.data])

  if (home.isPending) {
    return (
      <StudentShell>
        <Skeleton className="mt-6 h-7 w-24" />
        <Skeleton className="mt-4 h-24 w-full rounded-2xl" />
        <Skeleton className="mt-4 h-20 w-full rounded-2xl" />
        <p lang="th" className="mt-6 text-base text-muted">
          กำลังโหลดรางวัล
        </p>
      </StudentShell>
    )
  }

  if (home.isError || !home.data) {
    return null
  }

  const shown = balance ?? home.data.student.balance

  return (
    <StudentShell tabs>
      <header className="flex items-start justify-between gap-3 pt-2">
        <div>
          <p lang="th" className="text-sub text-muted">
            ใช้คะแนนของคุณ
          </p>
          <h1 className="mt-1 text-2xl font-semibold tracking-tight text-ink">รางวัล</h1>
        </div>
        <span className="shrink-0 rounded-full bg-subtle px-3 py-1.5 text-sub font-medium text-ink">
          <span className="num">{formatPoints(shown)}</span>{' '}
          <span lang="th">คะแนน</span>
        </span>
      </header>

      <RewardsPanel base="/student" profilePath="/student/bag" balance={shown} onBalance={setBalance} />

      <div className="pb-6" />
      <StudentTabs />
    </StudentShell>
  )
}
