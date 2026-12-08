import { useEffect, useState } from 'react'
import { formatPoints } from '../shared/format'
import { useStudentHome } from '../shared/student-home'
import { BagPanel } from '../shared/student-panels'
import { Skeleton, StudentShell, StudentTabs } from '../shared/ui/student'

// What the student is holding and what they already received. Reachable from
// their own home, so a voucher does not require a live class token to find.
export function StudentBagRoute() {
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
        <Skeleton className="mt-4 h-28 w-full rounded-2xl" />
        <p lang="th" className="mt-6 text-base text-muted">
          กำลังโหลดกระเป๋า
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
            รางวัลที่แลกไว้
          </p>
          <h1 className="mt-1 text-2xl font-semibold tracking-tight text-ink">กระเป๋า</h1>
        </div>
        <span className="shrink-0 rounded-full bg-subtle px-3 py-1.5 text-sub font-medium text-ink">
          <span className="num">{formatPoints(shown)}</span>{' '}
          <span lang="th">คะแนน</span>
        </span>
      </header>

      <BagPanel base="/student" profilePath="/student/bag" balance={shown} onBalance={setBalance} />

      <div className="pb-6" />
      <StudentTabs />
    </StudentShell>
  )
}
