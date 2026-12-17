import { Navigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { meQuery } from '../shared/api/ops/session'
import { StudentLoginRoute } from './student-login'

// The front door is the student sign-in page: a student who opens the site
// lands one step from their classes. A signed-in member of staff is sent to
// their courses instead. There is deliberately no staff link here -- staff
// reach /login by its own address.
export function RootRoute() {
  const me = useQuery({ ...meQuery, retry: false, networkMode: 'always' })
  if (me.data) return <Navigate to="/courses" replace />
  return <StudentLoginRoute />
}
