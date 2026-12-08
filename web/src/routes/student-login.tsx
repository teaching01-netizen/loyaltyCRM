import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { useMutation } from '@tanstack/react-query'
import { post, ProblemError } from '../shared/api/client'
import type { StudentIdentity } from '../shared/api/types'

// The student door. A number and a phone, which is the identity the school
// already holds: no password to invent, reset or forget.
//
// It is the second door, not a replacement: scanning a code stays the visit a
// student makes in a corridor, and this is the one they make at home.
export function StudentLoginRoute() {
  const navigate = useNavigate()
  const [wcode, setWcode] = useState('')
  const [phone, setPhone] = useState('')
  const [error, setError] = useState<string | null>(null)

  const signIn = useMutation({
    mutationFn: () =>
      post<StudentIdentity>('/student/login', {
        wcode: wcode.trim().toUpperCase(),
        phone: phone.replace(/[^0-9]/g, ''),
      }),
    onSuccess: () => {
      setError(null)
      navigate('/student', { replace: true })
    },
    onError: (err) => {
      // One message for a wrong number and a wrong phone, because two would
      // let a stranger learn which number exists by the answer they get.
      const code = err instanceof ProblemError ? err.problem.code : ''
      setError(
        code === 'RATE_LIMITED'
          ? 'ลองหลายครั้งเกินไป รอสักครู่แล้วลองอีกครั้ง'
          : code === 'ACCOUNT_EXPIRED'
            ? 'บัญชีนักเรียนหมดอายุ สอบถามที่ออฟฟิศ'
            : code === 'STUDENT_TERMINATED'
              ? 'บัญชีของคุณปิดอยู่ สอบถามที่ออฟฟิศ'
              : 'เลขนักเรียนหรือเบอร์มือถือไม่ตรงกัน',
      )
    },
  })

  const ready = wcode.trim().length >= 7 && phone.replace(/[^0-9]/g, '').length === 10

  return (
    <main className="mx-auto flex min-h-[100dvh] w-full max-w-[26rem] flex-col px-6 pb-10 pt-12">
      <div className="flex-1">
        <Link to="/" className="text-sub text-muted">
          ย้อนกลับ
        </Link>

        <h1 lang="th" className="mt-6 text-xl leading-snug text-ink">
          เข้าสู่ระบบ
        </h1>
        <p lang="th" className="mt-2 text-base leading-relaxed text-body">
          ใช้เลขนักเรียนและเบอร์มือถือที่ลงทะเบียนไว้กับโรงเรียน
        </p>

        <form
          className="mt-8"
          onSubmit={(event) => {
            event.preventDefault()
            signIn.mutate()
          }}
        >
          <label className="block">
            <span lang="th" className="mb-2 block text-sub font-medium text-ink">
              เลขนักเรียน
            </span>
            <input
              name="wcode"
              inputMode="text"
              autoCapitalize="characters"
              autoComplete="username"
              spellCheck={false}
              required
              placeholder="W000000"
              value={wcode}
              onChange={(event) => setWcode(event.target.value.toUpperCase())}
              className="num h-12 w-full rounded-md border border-line bg-surface px-3 text-md text-ink outline-none focus:border-blue"
            />
          </label>

          <label className="mt-4 block">
            <span lang="th" className="mb-2 block text-sub font-medium text-ink">
              เบอร์มือถือ
            </span>
            <input
              name="phone"
              inputMode="numeric"
              autoComplete="tel"
              required
              placeholder="08X-XXX-XXXX"
              value={phone}
              onChange={(event) => setPhone(event.target.value)}
              className="num h-12 w-full rounded-md border border-line bg-surface px-3 text-md text-ink outline-none focus:border-blue"
            />
            <span lang="th" className="mt-2 block text-sub text-muted">
              เบอร์ของนักเรียนหรือผู้ปกครองที่โรงเรียนมีอยู่
            </span>
          </label>

          {error ? (
            <p role="alert" className="mt-4 text-sub text-red">
              {error}
            </p>
          ) : null}

          <button
            type="submit"
            disabled={!ready || signIn.isPending}
            className="mt-6 h-12 w-full rounded-md bg-ink text-base font-medium text-surface disabled:opacity-40"
          >
            {signIn.isPending ? 'กำลังเข้าสู่ระบบ' : 'เข้าสู่ระบบ'}
          </button>
        </form>

        <p lang="th" className="mt-6 text-sub leading-relaxed text-muted">
          ลืมเบอร์ หรือยังไม่ได้ผูกบัญชี? สอบถามที่ออฟฟิศได้เลย
        </p>
      </div>

      <div className="border-t border-line pt-4">
        <p className="text-sub text-muted">
          <Link to="/" className="text-muted hover:text-ink">
            <span lang="th">สแกนโค้ดเพื่อเช็คอิน</span>
          </Link>
        </p>
      </div>
    </main>
  )
}
