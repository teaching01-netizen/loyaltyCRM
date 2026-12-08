import { useEffect } from 'react'
import { useNavigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { api } from './api/client'
import { qk } from './api/keys'
import type { StudentHome } from './api/types'

// The signed-in student's data, asked for the same way on every pocket page.
// A 401 here means the student session ended, so the redirect is an effect, not
// a write during render.
export function useStudentHome() {
  const navigate = useNavigate()
  const query = useQuery({
    queryKey: qk.studentHome(),
    queryFn: () => api<StudentHome>('/student/me'),
    retry: false,
  })

  useEffect(() => {
    if (query.isError) {
      navigate('/student/login', { replace: true })
    }
  }, [query.isError, navigate])

  return query
}
