import { useStudentData, type StudentSurface } from '../shared/student-data'
import { BagPanel } from '../shared/student-panels'
import { Skeleton, StudentShell, StudentTabs } from '../shared/ui/student'
import { formatPoints } from '../shared/format'

const SURFACE: StudentSurface = { base: '/student', profilePath: '/student/bag', signedIn: true }

// What the student is holding and what they already received. Reachable from
// their own home, so a voucher does not require a live class token to find.
export function StudentBagRoute() {
  const { bag, balance } = useStudentData(SURFACE)

  if (bag.isPending) {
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

  if (bag.isError || !bag.data) {
    return null
  }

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
          <span className="num">{formatPoints(balance)}</span>{' '}
          <span lang="th">คะแนน</span>
        </span>
      </header>

      <BagPanel surface={SURFACE} />

      <div className="pb-6" />
      <StudentTabs />
    </StudentShell>
  )
}