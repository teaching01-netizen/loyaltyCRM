import { useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useMutation } from '@tanstack/react-query'
import { problemDetail } from '../shared/api/client'
import { signInStaff } from '../shared/api/ops/session'

import { WarwickLogo } from '../shared/ui/student'
import { Button } from '../shared/ui/button'

// safeNextPath resolves a post-login `next` value to a same-origin path
// (SEC-008). String prefix checks are not enough: WHATWG URL parsing treats
// a backslash as a path separator for special schemes, so `/\evil.example`
// is cross-origin in Chromium despite starting with a single slash, and
// `/%5cevil.example` decodes to the same trap. Backslash, whitespace and
// control characters are therefore rejected outright, the value is parsed
// against our own origin, and only a verified same-origin
// pathname+search+hash is ever followed.
export function safeNextPath(next: string | null, origin: string): string {
  if (!next || /[\s\\\u0000-\u001f\u007f]/.test(next)) return '/courses'
  let decoded = next
  try {
    decoded = decodeURIComponent(next)
  } catch {
    return '/courses'
  }
  if (decoded.includes('\\')) return '/courses'
  try {
    const url = new URL(next, origin)
    if (url.origin !== origin || url.pathname.startsWith('//')) return '/courses'
    return `${url.pathname}${url.search}${url.hash}`
  } catch {
    return '/courses'
  }
}

export function staffDestination(me: {must_change_password?: boolean}, next: string | null) {
  const target = safeNextPath(next, window.location.origin)
  return me.must_change_password ? '/account/password?next=' + encodeURIComponent(target) : target
}

export function LoginRoute() {
  const [params] = useSearchParams()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')

  const signIn = useMutation({
    mutationFn: () => signInStaff(email, password),
    onSuccess: (me) => {
      window.location.assign(staffDestination(me, params.get('next')))
    },
  })

  const error = signIn.error ? problemDetail(signIn.error, 'Could not sign in. Check your connection and try again.') : null

  return (
    <main className="staff-ui flex bg-surface min-h-[100dvh] items-center justify-center px-6">
      <form
        className="w-full max-w-search"
        onSubmit={(event) => {
          event.preventDefault()
          signIn.mutate()
        }}
      >
        <WarwickLogo className="mb-10 w-36" />
        <h1>
          Sign in
        </h1>
        <p className="mt-1 text-sub text-secondary">
          For teachers and staff
        </p>

        <div className="mt-8 space-y-4">
          <label className="block">
            <span className="mb-2 block text-sub font-medium text-ink">
              Email
            </span>
            <input
              type="email"
              name="email"
              autoComplete="username"
              required
              value={email}
              onChange={(event) => setEmail(event.target.value)}
              className="h-11 md:h-10 w-full rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep focus:ring-2 focus:ring-tealdeep"
            />
          </label>

          <label className="block">
            <span className="mb-2 block text-sub font-medium text-ink">
              Password
            </span>
            <input
              type="password"
              name="password"
              autoComplete="current-password"
              required
              value={password}
              onChange={(event) => setPassword(event.target.value)}
              className="h-11 md:h-10 w-full rounded-md border border-line bg-surface px-3 text-base text-ink outline-none focus:border-tealdeep focus:ring-2 focus:ring-tealdeep"
            />
          </label>

          {error ? (
            <p role="alert" className="text-sub text-red">
              {error}
            </p>
          ) : null}

          <Button variant="primary" type="submit" className="w-full" pending={signIn.isPending} pendingLabel="Signing in…">
            Sign in
          </Button>
          <details><summary>Forgot your password?</summary>Ask a staff administrator to verify your identity and issue a temporary password. You’ll choose your own when you sign in.</details>
        </div>
      </form>
    </main>
  )
}
