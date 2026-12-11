import { useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useMutation } from '@tanstack/react-query'
import { ProblemError } from '../shared/api/client'
import { signInStaff } from '../shared/api/ops/session'

import { Button } from '../shared/ui/button'

export function LoginRoute() {
  const [params] = useSearchParams()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')

  const signIn = useMutation({
    mutationFn: () => signInStaff(email, password),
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
        className="w-full max-w-search"
        onSubmit={(event) => {
          event.preventDefault()
          signIn.mutate()
        }}
      >
        <h1 className="text-lg">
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
              {error.problem.detail}
            </p>
          ) : null}

          <Button type="submit" className="w-full" pending={signIn.isPending} pendingLabel="Signing in…">
            Sign in
          </Button>
        </div>
      </form>
    </main>
  )
}
