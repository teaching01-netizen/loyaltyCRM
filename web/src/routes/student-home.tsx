import { useNavigate } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, post, ProblemError } from '../shared/api/client'
import { qk } from '../shared/api/keys'
import { formatPoints } from '../shared/format'
import type { StudentClass, StudentHome } from '../shared/api/types'

// The signed-in student's own page. It exists for the visit a student makes at
// home, so the one loud thing is the class they can walk into now.
export function StudentHomeRoute() {
  const navigate = useNavigate()
  const queryClient = useQueryClient()

  const home = useQuery({
    queryKey: qk.studentHome(),
    queryFn: () => api<StudentHome>('/student/me'),
    retry: false,
  })

  const checkIn = useMutation({
    mutationFn: (sessionId: number) => post(`/student/classes/${sessionId}/checkin`),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: qk.studentHome() })
    },
  })

  if (home.isError) {
    navigate('/student/login', { replace: true })
    return null
  }

  if (home.isPending) {
    return (
      <main className="mx-auto w-full max-w-[26rem] px-5 pt-12">
        <p lang="th" className="text-base text-muted">
          กำลังโหลด
        </p>
      </main>
    )
  }

  const live = home.data.classes.filter((row) => row.status === 'live')
  const later = home.data.classes.filter((row) => row.status !== 'live')
  const error = checkIn.error instanceof ProblemError ? checkIn.error.problem.detail : null

  return (
    <main className="mx-auto flex min-h-[100dvh] w-full max-w-[26rem] flex-col px-5 pb-10 pt-10">
      <div className="flex items-baseline gap-2">
        <h1 className="text-xl text-ink">{home.data.student.nickname || home.data.student.full_name}</h1>
        <div className="flex-1" />
        <button
          type="button"
          onClick={() => {
            void post('/student/logout').then(() => navigate('/student/login', { replace: true }))
          }}
          className="text-sub text-muted"
        >
          <span lang="th">ออก</span>
        </button>
      </div>

      <p lang="th" className="mt-1 text-base text-muted">
        <span className="num">{home.data.student.wcode}</span> ·{' '}
        <span className="num">{formatPoints(home.data.student.balance)}</span> คะแนน
      </p>

      {error ? (
        <p role="alert" className="mt-4 text-sub text-red">
          {error}
        </p>
      ) : null}

      {live.length === 0 && later.length === 0 ? (
        <div className="mt-10">
          <p lang="th" className="text-base text-ink">
            วันนี้ยังไม่มีคลาส
          </p>
          <p lang="th" className="mt-1 text-sub text-muted">
            คลาสที่ครูเปิดอยู่จะขึ้นที่นี่
          </p>
        </div>
      ) : null}

      {live.length > 0 ? (
        <ul className="mt-8">
          {live.map((row) => (
            <ClassRow key={row.session_id} row={row} onCheckIn={checkIn.mutate} busy={checkIn.isPending} />
          ))}
        </ul>
      ) : null}

      {later.length > 0 ? (
        <>
          <p lang="th" className="mt-8 text-sub text-muted">
            คลาสถัดไป
          </p>
          <ul className="mt-1">
            {later.map((row) => (
              <li key={row.session_id} className="border-b border-line py-3">
                <p className="text-base text-muted">{row.course_name}</p>
                <p lang="th" className="mt-0.5 text-sub text-muted">
                  {row.session_name}
                </p>
              </li>
            ))}
          </ul>
        </>
      ) : null}
    </main>
  )
}

function ClassRow({
  row,
  onCheckIn,
  busy,
}: {
  row: StudentClass
  onCheckIn: (sessionId: number) => void
  busy: boolean
}) {
  return (
    <li className="border-b border-line py-3">
      <div className="flex items-center gap-3">
        <div className="min-w-0 flex-1">
          <p className="truncate text-base font-medium text-ink">{row.course_name}</p>
          <p lang="th" className="mt-0.5 text-sub text-muted">
            {row.session_name} · <span className="num">{row.points}</span> คะแนน
          </p>
        </div>

        {row.checked_in ? (
          <span lang="th" className="shrink-0 text-sub text-muted">
            เช็คอินแล้ว
          </span>
        ) : row.can_check_in ? (
          <button
            type="button"
            onClick={() => onCheckIn(row.session_id)}
            disabled={busy}
            className="h-9 shrink-0 rounded-md bg-ink px-4 text-sub font-medium text-surface disabled:opacity-40"
          >
            <span lang="th">เช็คอิน</span>
          </button>
        ) : (
          <span lang="th" className="shrink-0 text-sub text-muted">
            ยังไม่เปิด
          </span>
        )}
      </div>
    </li>
  )
}
