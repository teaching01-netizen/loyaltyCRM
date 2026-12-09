import { useEffect, useRef } from 'react'
import { useMutation, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query'
import { useNavigate } from 'react-router-dom'
import { api, del, post } from './api/client'
import { qk } from './api/keys'
import type { StudentBagRow, StudentCatalogue, StudentCourseDetail, StudentHome, StudentProfile } from './api/types'
import { snackbar } from './snackbar'

// The student's data, in one place. Every pocket surface — signed-in pages
// and the QR token page — reads its catalogue, bag and balance from here, so
// the four copies that used to mirror the balance (home cache, callbacks,
// per-route state) collapse into one server snapshot plus optimistic
// mutations. The server stays authoritative: optimistic patches roll back
// on refusal, and every settle applies the balance the server returned.
//
// surface.base is the API prefix ('/student' or '/checkin/<token>');
// surface.profilePath is where bag+balance read from. catalogue/bag default
// on; the home page passes both false (it needs only the home snapshot).
export type StudentSurface = {
  base: string
  profilePath: string
  signedIn: boolean
  catalogue?: boolean
  bag?: boolean
  // Home polls for a class going live while the student watches the page,
  // instead of asking them to reload. Opt-in: only the Home surface sets
  // it, so rewards/bag visits do not inherit the interval.
  homePoll?: boolean
}

type Snapshots = {
  catalogue?: StudentCatalogue
  bag?: StudentProfile
  home?: StudentHome
}

export function useStudentData(surface: StudentSurface) {
  const { base, profilePath, signedIn } = surface
  const wantCatalogue = surface.catalogue ?? true
  const wantBag = surface.bag ?? true
  const queryClient = useQueryClient()
  const navigate = useNavigate()

  const catalogueKey = qk.studentCatalogue(base)
  const bagKey = qk.studentBag(base)
  const homeKey = qk.studentHome()
  const scope = { id: `student:${base}` }

  const catalogue = useQuery({
    queryKey: catalogueKey,
    queryFn: () => api<StudentCatalogue>(`${base}/rewards`),
    enabled: wantCatalogue,
    retry: false,
  })

  const bag = useQuery({
    queryKey: bagKey,
    queryFn: () => api<StudentProfile>(profilePath),
    enabled: wantBag,
    retry: false,
  })

  const home = useQuery({
    queryKey: homeKey,
    queryFn: () => api<StudentHome>('/student/me'),
    enabled: signedIn,
    retry: false,
    // Visible-page polling only (the default pauses off-focus): one small
    // snapshot every 20s is the price of a class appearing on its own.
    refetchInterval: surface.homePoll ? 20_000 : false,
    refetchOnWindowFocus: surface.homePoll ? true : undefined,
  })

  // A signed-in student's session ending is a redirect: an effect, never
  // a write during render.
  const homeError = home.isError
  useEffect(() => {
    if (signedIn && homeError) {
      navigate('/student/login', { replace: true })
    }
  }, [signedIn, homeError, navigate])

  const balance =
    catalogue.data?.balance ?? bag.data?.student.balance ?? home.data?.student.balance ?? 0

  function capture(): Snapshots {
    return {
      catalogue: queryClient.getQueryData<StudentCatalogue>(catalogueKey),
      bag: queryClient.getQueryData<StudentProfile>(bagKey),
      home: queryClient.getQueryData<StudentHome>(homeKey),
    }
  }

  function restore(prev: Snapshots) {
    if (prev.catalogue) queryClient.setQueryData(catalogueKey, prev.catalogue)
    if (prev.bag) queryClient.setQueryData(bagKey, prev.bag)
    if (prev.home) queryClient.setQueryData(homeKey, prev.home)
  }

  // Every snapshot carries its own balance field; patch them together so no
  // surface can show a balance another surface has already moved past.
  function applyBalance(value: number) {
    queryClient.setQueryData<StudentCatalogue>(catalogueKey, (old) =>
      old ? { ...old, balance: value } : old,
    )
    queryClient.setQueryData<StudentProfile>(bagKey, (old) =>
      old ? { ...old, student: { ...old.student, balance: value } } : old,
    )
    queryClient.setQueryData<StudentHome>(homeKey, (old) =>
      old ? { ...old, student: { ...old.student, balance: value } } : old,
    )
  }

  const inFlightRewards = useRef<Set<number>>(new Set())

  const redeem = useMutation({
    scope,
    mutationFn: (rewardId: number) =>
      post<{ balance: number }>(`${base}/redeem`, { reward_id: rewardId }),
    onMutate: async (rewardId) => {
      await queryClient.cancelQueries({ queryKey: catalogueKey })
      const prev = capture()
      const reward = prev.catalogue?.rewards.find((r) => r.reward_id === rewardId)
      if (reward && prev.catalogue) {
        const next = prev.catalogue.balance - reward.points
        // Balance moves now; the row's redeemed flag flips only on success,
        // so the pending row stays put with its spinner meanwhile.
        queryClient.setQueryData<StudentCatalogue>(catalogueKey, {
          ...prev.catalogue,
          balance: next,
        })
        applyBalance(next)
      }
      return { prev }
    },
    onSuccess: (data, rewardId) => {
      applyBalance(data.balance)
      queryClient.setQueryData<StudentCatalogue>(catalogueKey, (old) =>
        old
          ? {
              ...old,
              rewards: old.rewards.map((r) =>
                r.reward_id === rewardId ? { ...r, redeemed: true } : r,
              ),
            }
          : old,
      )
      void queryClient.invalidateQueries({ queryKey: bagKey })
      if (signedIn) void queryClient.invalidateQueries({ queryKey: homeKey })
    },
    onError: (_err, _id, ctx) => {
      if (ctx?.prev) restore(ctx.prev)
    },
    onSettled: (_data, _err, rewardId) => {
      inFlightRewards.current.delete(rewardId)
    },
  })

  // Double-taps: the scope serializes writes, and this guard drops a repeat
  // for a reward already in flight. The in-flight set is a ref, not render
  // state: two taps in the same frame must still collapse to one spend.
  // The ledger remains the backstop (balance can't go below zero).
  function redeemReward(rewardId: number) {
    if (inFlightRewards.current.has(rewardId)) return
    // Live cache, not the render closure: the snackbar's Undo action is
    // stored at cancel time, when this closure's catalogue still shows
    // the reward redeemed — reading it here would guard the undo away.
    const row = queryClient
      .getQueryData<StudentCatalogue>(catalogueKey)
      ?.rewards.find((r) => r.reward_id === rewardId)
    if (row?.redeemed) return
    inFlightRewards.current.add(rewardId)
    redeem.mutate(rewardId)
  }

  const cancel = useMutation({
    scope,
    mutationFn: (row: StudentBagRow) =>
      del<{ balance: number }>(`${base}/redemptions/${row.redemption_id}`),
    onMutate: async (row) => {
      await queryClient.cancelQueries({ queryKey: bagKey })
      const prev = capture()
      if (prev.bag) {
        queryClient.setQueryData<StudentProfile>(bagKey, {
          ...prev.bag,
          bag: prev.bag.bag.filter((r) => r.redemption_id !== row.redemption_id),
        })
        applyBalance(prev.bag.student.balance + row.points)
      }
      return { prev }
    },
    onSuccess: (data, row) => {
      applyBalance(data.balance)
      // The cancelled reward is redeemable again right now — patch before
      // the refetch lands so an immediate Undo isn't guarded away.
      queryClient.setQueryData<StudentCatalogue>(catalogueKey, (old) =>
        old
          ? {
              ...old,
              rewards: old.rewards.map((r) =>
                r.reward_id === row.reward.reward_id ? { ...r, redeemed: false } : r,
              ),
            }
          : old,
      )
      void queryClient.invalidateQueries({ queryKey: catalogueKey })
      if (signedIn) void queryClient.invalidateQueries({ queryKey: homeKey })
      snackbar.show('ยกเลิกการจองแล้ว · คะแนนคืนแล้ว', {
        label: 'เลิกทำ',
        onAction: () => redeemReward(row.reward.reward_id),
      })
    },
    onError: (_err, _row, ctx) => {
      if (ctx?.prev) restore(ctx.prev)
    },
  })

  return { catalogue, bag, home, balance, redeem, redeemReward, cancel }
}

// One enrolled course for the signed-in detail page: meta, every session,
// server-counted progress. Kept out of useStudentData because the surfaces
// there are catalogue/bag/home shaped; this is one course, on demand.
export function useStudentCourseDetail(courseId: number) {
  return useQuery({
    queryKey: qk.studentCourse(courseId),
    queryFn: () => api<StudentCourseDetail>(`/student/courses/${courseId}`),
    enabled: courseId > 0,
    retry: false,
  })
}

// Tab prefetch. The pocket's three tabs are its whole navigation, and a tap
// that lands on a skeleton feels slow even when the request is fast. These
// warm the same TanStack cache the tabs read (30s staleTime makes warming
// safe): on pointer-down, and -- for rewards/bag -- once from Home when the
// browser is idle, so the common tab tap is already answered.
export function prefetchStudentHome(client: QueryClient) {
  void client.prefetchQuery({
    queryKey: qk.studentHome(),
    queryFn: () => api<StudentHome>('/student/me'),
  })
}

export function prefetchStudentCatalogue(client: QueryClient) {
  void client.prefetchQuery({
    queryKey: qk.studentCatalogue('/student'),
    queryFn: () => api<StudentCatalogue>('/student/rewards'),
  })
}

export function prefetchStudentBag(client: QueryClient) {
  void client.prefetchQuery({
    queryKey: qk.studentBag('/student'),
    queryFn: () => api<StudentProfile>('/student/bag'),
  })
}

export function prefetchStudentCourse(client: QueryClient, courseId: number) {
  void client.prefetchQuery({
    queryKey: qk.studentCourse(courseId),
    queryFn: () => api<StudentCourseDetail>(`/student/courses/${courseId}`),
  })
}

// Once Home has its snapshot, warm the other two tabs during idle time. The
// payloads are small (image URLs, not images) and the 30s staleTime bounds
// any waste when the student never taps.
export function useStudentTabPrefetch(enabled: boolean) {
  const queryClient = useQueryClient()
  useEffect(() => {
    if (!enabled) return
    let cancelled = false
    const run = () => {
      if (cancelled) return
      prefetchStudentCatalogue(queryClient)
      prefetchStudentBag(queryClient)
    }
    const idle = window as Window & {
      requestIdleCallback?: (cb: () => void, opts?: { timeout: number }) => number
      cancelIdleCallback?: (handle: number) => void
    }
    if (idle.requestIdleCallback) {
      const handle = idle.requestIdleCallback(run, { timeout: 2500 })
      return () => {
        cancelled = true
        idle.cancelIdleCallback?.(handle)
      }
    }
    const timer = setTimeout(run, 1200)
    return () => {
      cancelled = true
      clearTimeout(timer)
    }
  }, [enabled, queryClient])
}
