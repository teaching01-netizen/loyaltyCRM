import { Navigate, Link } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { api } from '../shared/api/client'
import { qk } from '../shared/api/keys'
import type { Me } from '../shared/api/types'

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
    <main className="mx-auto flex min-h-[100dvh] w-full max-w-[26rem] flex-col px-6 pb-10 pt-16">
      <div className="flex-1">
        <p className="text-sub text-muted">Warwick Institute</p>

        <h1 lang="th" className="mt-3 text-xl leading-snug text-ink">
          เข้าเรียนในคลาสวันนี้
        </h1>

        <p lang="th" className="mt-3 text-md leading-relaxed text-body">
          สแกนโค้ดที่ครูเปิดอยู่ในห้องเรียน แล้วเช็คอินได้เลย
        </p>

        <ol className="mt-8 space-y-3">
          <Step n="1" text="เปิดกล้องหรือแอปที่สแกนโค้ดได้" />
          <Step n="2" text="สแกนโค้ดบนจอที่ครูเปิดอยู่" />
          <Step n="3" text="กดเช็คอิน แล้วรับคะแนนของคลาสนั้น" />
        </ol>

        <p lang="th" className="mt-8 text-sub leading-relaxed text-muted">
          ไม่มีโค้ด? ขอจากครูผู้สอนได้เลย ทุกคลาสมีโค้ดของตัวเอง
        </p>

        <p className="mt-4 text-sub">
          <Link to="/student/login" className="text-muted hover:text-ink">
            <span lang="th">มีเลขนักเรียนแล้ว? เข้าสู่ระบบ</span>
          </Link>
        </p>
      </div>

      <div className="border-t border-line pt-4">
        <p className="text-sub text-muted">
          <span lang="th">ครูและเจ้าหน้าที่</span> ·{' '}
          <Link to="/login" className="text-muted hover:text-ink">
            <span lang="th">เข้าสู่ระบบ</span>
          </Link>
        </p>
      </div>
    </main>
  )
}

function Step({ n, text }: { n: string; text: string }) {
  return (
    <li className="flex items-start gap-3">
      <span
        aria-hidden="true"
        className="num mt-0.5 flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-subtle text-sub text-ink"
      >
        {n}
      </span>
      <span lang="th" className="text-base leading-relaxed text-ink">
        {text}
      </span>
    </li>
  )
}
