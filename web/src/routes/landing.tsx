import { Navigate, Link } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { api } from '../shared/api/client'
import { qk } from '../shared/api/keys'
import type { Me } from '../shared/api/types'
import { BrandMark, LandingSpot, QrIcon, StudentShell } from '../shared/ui/student'

// The front door. A student standing in a corridor with a phone is the person
// this product is for, so the front door is theirs and it says one thing: scan
// the code the teacher has open. Staff sign-in is one quiet line at the bottom,
// because a teacher knows they are a teacher and a student should not read the
// word "staff" before they know where to go.
export function LandingRoute() {
  const me = useQuery({
    queryKey: qk.me(),
    queryFn: () => api<Me>('/auth/me'),
    retry: false,
    staleTime: 5 * 60_000,
  })

  // A signed-in coordinator lands on their work, not on a poster.
  if (me.data) {
    return <Navigate to="/courses" replace />
  }

  return (
    <StudentShell>
      <div className="flex-1 pt-6">
        <BrandMark />

        <h1 lang="th" className="mt-10 text-2xl font-semibold leading-snug tracking-tight text-ink">
          เข้าเรียนในคลาสวันนี้
        </h1>
        <p lang="th" className="mt-3 text-md leading-relaxed text-body">
          สแกนโค้ดที่ครูเปิดอยู่ในห้องเรียน แล้วเช็คอินได้เลย
        </p>

        <div className="mt-8 flex justify-center">
          <LandingSpot className="h-36 w-auto" />
        </div>

        <ol className="mt-6 space-y-3">
          <Step n="1" text="เปิดกล้องหรือแอปที่สแกนโค้ดได้" />
          <Step n="2" text="สแกนโค้ดบนจอที่ครูเปิดอยู่" />
          <Step n="3" text="กดเช็คอิน แล้วรับคะแนนของคลาสนั้น" />
        </ol>

        <Link
          to="/student/login"
          className="mt-8 flex h-[52px] items-center justify-center gap-2 rounded-xl bg-tealdeep text-base font-medium text-surface transition-colors duration-140 hover:bg-tealdark"
        >
          <QrIcon />
          <span lang="th">มีเลขนักเรียนแล้ว? เข้าสู่ระบบ</span>
        </Link>
        <p lang="th" className="mt-4 text-center text-sub leading-relaxed text-muted">
          ไม่มีโค้ด? ขอจากครูผู้สอนได้เลย ทุกคลาสมีโค้ดของตัวเอง
        </p>
      </div>

      <div className="mt-10 border-t border-line pt-5">
        <p className="text-center text-sub text-muted">
          <span lang="th">ครูและเจ้าหน้าที่</span> ·{' '}
          <Link to="/login" className="font-medium text-muted underline-offset-4 transition-colors hover:text-ink hover:underline">
            <span lang="th">เข้าสู่ระบบ</span>
          </Link>
        </p>
      </div>
    </StudentShell>
  )
}

function Step({ n, text }: { n: string; text: string }) {
  return (
    <li className="flex items-center gap-3.5 rounded-xl border border-line bg-surface px-4 py-3.5 shadow-[0_1px_2px_rgb(0_0_0/0.03)]">
      <span
        aria-hidden="true"
        className="num flex h-7 w-7 shrink-0 items-center justify-center rounded-full bg-subtle text-sub font-semibold text-ink"
      >
        {n}
      </span>
      <span lang="th" className="text-base leading-relaxed text-ink">
        {text}
      </span>
    </li>
  )
}
