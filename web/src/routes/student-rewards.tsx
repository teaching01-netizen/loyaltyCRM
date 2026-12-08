import { useStudentData, type StudentSurface } from '../shared/student-data'
import { RewardsPanel } from '../shared/student-panels'
import { Skeleton, StudentShell, StudentTabs } from '../shared/ui/student'
import { formatPoints } from '../shared/format'

const SURFACE: StudentSurface = { base: '/student', profilePath: '/student/bag', signedIn: true }

// A signed-in student's rewards, reachable from their own home rather than only
// from a code a teacher happened to be projecting.
export function StudentRewardsRoute() {
  const { catalogue, balance } = useStudentData(SURFACE)

  if (catalogue.isPending) {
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

  if (catalogue.isError || !catalogue.data) {
    return null
  }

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
          <span className="num">{formatPoints(balance)}</span>{' '}
          <span lang="th">คะแนน</span>
        </span>
      </header>

      <RewardsPanel surface={SURFACE} />

      <div className="pb-6" />
      <StudentTabs />
    </StudentShell>
  )
}