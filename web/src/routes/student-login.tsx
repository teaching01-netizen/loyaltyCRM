import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { useMutation } from '@tanstack/react-query'
import { post, ProblemError } from '../shared/api/client'
import type { StudentIdentity } from '../shared/api/types'
import {
  BackIcon,
  BrandMark,
  ErrorBanner,
  Field,
  PhoneIcon,
  PrimaryButton,
  QrIcon,
  StudentShell,
  UserIcon,
} from '../shared/ui/student'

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
    <StudentShell>
      <div className="flex-1 pt-2">
        <div className="flex items-center justify-between">
          <BrandMark />
          <Link to="/" className="flex min-h-[44px] items-center gap-1 rounded-md text-base text-muted transition-colors hover:text-ink">
            <BackIcon />
            <span lang="th">ย้อนกลับ</span>
          </Link>
        </div>

        <h1 lang="th" className="mt-10 text-2xl font-semibold leading-snug tracking-tight text-ink">
          เข้าสู่ระบบ
        </h1>
        <p lang="th" className="mt-2.5 text-md leading-relaxed text-body">
          ใช้เลขนักเรียนและเบอร์มือถือที่ลงทะเบียนไว้กับโรงเรียน
        </p>

        <form
          className="mt-8 space-y-5"
          onSubmit={(event) => {
            event.preventDefault()
            if (ready && !signIn.isPending) signIn.mutate()
          }}
        >
          <Field
            id="student-wcode"
            label="เลขนักเรียน"
            name="wcode"
            inputMode="text"
            autoCapitalize="characters"
            autoComplete="username"
            spellCheck={false}
            required
            placeholder="W000000"
            value={wcode}
            onChange={(event) => setWcode(event.target.value.toUpperCase())}
            left={<UserIcon />}
          />
          <Field
            id="student-phone"
            label="เบอร์มือถือ"
            name="phone"
            inputMode="numeric"
            autoComplete="tel"
            required
            placeholder="08X-XXX-XXXX"
            value={phone}
            onChange={(event) => setPhone(event.target.value)}
            helper="เบอร์ของนักเรียนหรือผู้ปกครองที่โรงเรียนมีอยู่"
            left={<PhoneIcon />}
          />

          {error ? <ErrorBanner message={error} /> : null}

          <PrimaryButton type="submit" disabled={!ready} pending={signIn.isPending} pendingLabel="กำลังเข้าสู่ระบบ">
            <span lang="th">เข้าสู่ระบบ</span>
          </PrimaryButton>

          <p lang="th" className="flex items-start gap-2 rounded-lg bg-subtle px-3.5 py-3 text-sub leading-relaxed text-muted">
            <svg aria-hidden="true" width="16" height="16" viewBox="0 0 16 16" className="mt-0.5 shrink-0" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round">
              <circle cx="8" cy="8" r="6.5" />
              <path d="M8 7.2v3.3M8 4.9v.01" />
            </svg>
            เข้าสู่ระบบครั้งเดียว เครื่องนี้จะจำไว้ให้ ไม่ต้องพิมพ์อีกเมื่อกลับมาใช้
          </p>
        </form>

        <p lang="th" className="mt-6 text-sub leading-relaxed text-muted">
          ลืมเบอร์ หรือยังไม่ได้ผูกบัญชี? สอบถามที่ออฟฟิศได้เลย
        </p>
      </div>

      <div className="mt-10 border-t border-line pt-5">
        <Link
          to="/"
          className="flex h-[52px] items-center justify-center gap-2 rounded-xl border border-line bg-surface text-base font-medium text-ink transition-colors duration-140 hover:border-muted"
        >
          <QrIcon />
          <span lang="th">สแกนโค้ดเพื่อเช็คอิน</span>
        </Link>
      </div>
    </StudentShell>
  )
}
