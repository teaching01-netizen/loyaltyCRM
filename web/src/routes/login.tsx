import { useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useMutation } from '@tanstack/react-query'
import { post, ProblemError } from '../shared/api/client'
import type { Me } from '../shared/api/types'

export function LoginRoute() {
  const [params] = useSearchParams()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')

  const signIn = useMutation({
    mutationFn: () => post<Me>('/auth/login', { email, password }),
    onSuccess: () => {
      // Only a same-origin relative path is followed. An absolute URL from the
      // query string would be an open redirect.
      const next = params.get('next')
      const safe = next && next.startsWith('/') && !next.startsWith('//') ? next : '/courses'
      window.location.assign(safe)
    },
  })

  const error = signIn.error instanceof ProblemError ? signIn.error : null

  return (
    <main className="flex min-h-[100dvh] items-center justify-center px-6">
      <form
        className="w-full max-w-[24rem]"
        onSubmit={(event) => {
          event.preventDefault()
          signIn.mutate()
        }}
      >
        <h1 lang="th" className="text-lg">
          เข้าสู่ระบบ
        </h1>
        <p lang="th" className="mt-1 text-sub text-muted">
          สำหรับครูและเจ้าหน้าที่
        </p>

        <div className="mt-8 space-y-4">
          <label className="block">
            <span lang="th" className="mb-2 block text-sub font-medium text-ink">
              อีเมล
            </span>
            <input
              type="email"
              name="email"
              autoComplete="username"
              required
              value={email}
              onChange={(event) => setEmail(event.target.value)}
              className="h-10 w-full rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep"
            />
          </label>

          <label className="block">
            <span lang="th" className="mb-2 block text-sub font-medium text-ink">
              รหัสผ่าน
            </span>
            <input
              type="password"
              name="password"
              autoComplete="current-password"
              required
              value={password}
              onChange={(event) => setPassword(event.target.value)}
              className="h-10 w-full rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep"
            />
          </label>

          {error ? (
            <p role="alert" className="text-sub text-red">
              {error.problem.detail}
            </p>
          ) : null}

          <button
            type="submit"
            disabled={signIn.isPending}
            className="h-10 w-full rounded-md bg-tealdeep text-base font-medium text-surface transition-transform duration-140 ease-spring disabled:opacity-60"
          >
            {signIn.isPending ? 'กำลังเข้าสู่ระบบ' : 'เข้าสู่ระบบ'}
          </button>
        </div>
      </form>
    </main>
  )
}
