import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from 'react'
import { useMutation, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query'
import { useNavigate } from 'react-router-dom'
import { api, del, post, ProblemError } from './api/client'
import { qk } from './api/keys'
import type {
  CheckInInfo,
  PublicCheckIn,
  StudentBagRow,
  StudentCatalogue,
  StudentCourseDetail,
  StudentHome,
  StudentIdentity,
  StudentProfile,
  StudentReward,
} from './api/types'
import { snackbar } from './snackbar'
import { studentProblemCopy } from './student-copy'

// The Student pocket's data module, mounted once per pocket page by
// StudentPocketProvider. The signed-in pages and the QR token page differ
// only in how identity was proven — a login Capability or a scan Capability —
// so the provider is keyed by that kind and derives everything else (API
// base, profile path, polling, invalidation) from it. Callers no longer
// assemble a surface config, mount the hook twice, or re-derive the Balance:
// this module owns the snapshots, the one Balance, the affordability
// (nearest reward) rule, optimistic redeem/cancel with rollback, and — for
// the scan kind — restore/identify/check-in state.
//
// The server stays authoritative: optimistic patches roll back on refusal,
// and every settle applies the balance the server returned.
export type PocketKind = { type: 'login' } | { type: 'scan'; token: string }

type Snapshots = {
  catalogue?: StudentCatalogue
  bag?: StudentProfile
  home?: StudentHome
}

function useStudentPocketState(kind: PocketKind) {
  const signedIn = kind.type === 'login'
  const scanToken = kind.type === 'scan' ? kind.token : ''
  const base = signedIn ? '/student' : `/checkin/${encodeURIComponent(scanToken)}`
  const profilePath = signedIn ? '/student/bag' : `${base}/me`
  const queryClient = useQueryClient()
  const navigate = useNavigate()

  const catalogueKey = qk.studentCatalogue(base)
  const bagKey = qk.studentBag(base)
  const homeKey = qk.studentHome()
  const scope = { id: `student:${base}` }

  // Home polling is subscription-driven: the query runs only while a mounted
  // consumer (the Home page, via useStudentHomeInterest) wants it, so the
  // rewards/bag pages never inherit the 20s interval.
  const [homeWanted, setHomeWanted] = useState(false)
  const homeRefs = useRef(0)
  const registerHome = useCallback(() => {
    homeRefs.current += 1
    setHomeWanted(true)
  }, [])
  const unregisterHome = useCallback(() => {
    homeRefs.current = Math.max(0, homeRefs.current - 1)
    if (homeRefs.current === 0) setHomeWanted(false)
  }, [])

  // Scan-kind identity state. A reload restores via the session cookie
  // (restored query); typing the number identifies (mutation). Either path
  // proves the student, and only then do catalogue/bag queries fire — never
  // anonymously before the session the identify just minted.
  const [identifiedStudent, setIdentifiedStudent] = useState<StudentIdentity | null>(null)
  const [identifyError, setIdentifyError] = useState<string | null>(null)
  const [lastResult, setLastResult] = useState<PublicCheckIn | null>(null)
  const [checkInError, setCheckInError] = useState<string | null>(null)
  // The last balance a mutation settle returned, with its moment. It wins
  // over snapshots until a snapshot fetched after it lands, so the arrival
  // card and optimistic settles never show a balance a refetch already
  // moved past — and an other-device spend is never masked forever.
  const [settle, setSettle] = useState<{ value: number; at: number } | null>(null)

  const info = useQuery({
    queryKey: qk.checkin(scanToken),
    queryFn: () => api<CheckInInfo>(`/checkin/${encodeURIComponent(scanToken)}`),
    enabled: !signedIn && scanToken.length > 0,
    retry: false,
  })

  const restored = useQuery({
    queryKey: qk.studentSession(scanToken),
    queryFn: () => api<{ student: StudentIdentity }>(`${base}/me`),
    enabled: !signedIn && scanToken.length > 0,
    retry: false,
    staleTime: 5 * 60_000,
  })

  const student: StudentIdentity | null = identifiedStudent ?? restored.data?.student ?? null
  const proven = signedIn || student !== null

  const catalogue = useQuery({
    queryKey: catalogueKey,
    queryFn: () => api<StudentCatalogue>(`${base}/rewards`),
    enabled: proven,
    retry: false,
  })

  const bag = useQuery({
    queryKey: bagKey,
    queryFn: () => api<StudentProfile>(profilePath),
    enabled: proven,
    retry: false,
  })

  const home = useQuery({
    queryKey: homeKey,
    queryFn: () => api<StudentHome>('/student/me'),
    enabled: signedIn && homeWanted,
    retry: false,
    // Visible-page polling only (the default pauses off-focus): one small
    // snapshot every 20s is the price of a class appearing on its own.
    refetchInterval: homeWanted ? 20_000 : false,
    refetchOnWindowFocus: homeWanted ? true : undefined,
  })

  // A signed-in student's session ending (401) is a redirect: an effect,
  // never a write during render. Any other home failure (5xx, dropped
  // connection) is not a sign-out — no bounce to login; the 20s poll and
  // focus refetch carry on instead.
  const homeError = home.error
  useEffect(() => {
    if (signedIn && homeError instanceof ProblemError && homeError.problem.status === 401) {
      navigate('/student/login', { replace: true })
    }
  }, [signedIn, homeError, navigate])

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
      setSettle({ value: data.balance, at: Date.now() })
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
  function redeemReward(rewardId: number, opts?: { fromUndo?: boolean }) {
    if (inFlightRewards.current.has(rewardId)) return
    // Live cache, not the render closure: the snackbar's Undo action is
    // stored at cancel time, when this closure's catalogue still shows
    // the reward redeemed — reading it here would guard the undo away.
    const row = queryClient
      .getQueryData<StudentCatalogue>(catalogueKey)
      ?.rewards.find((r) => r.reward_id === rewardId)
    // Undo bypasses the redeemed flag: the cancel already settled
    // server-side when the snackbar was shown, so the flag is stale by
    // construction (patch/refetch race) and must not swallow an
    // explicit Undo. The server re-validates on redeem regardless.
    if (row?.redeemed && !opts?.fromUndo) return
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
      setSettle({ value: data.balance, at: Date.now() })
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
      snackbar.show('Reservation cancelled · points refunded', {
        label: 'Undo',
        onAction: () => redeemReward(row.reward.reward_id, { fromUndo: true }),
      })
    },
    onError: (_err, _row, ctx) => {
      if (ctx?.prev) restore(ctx.prev)
    },
  })

  const identifyMutation = useMutation({
    mutationFn: (wcode: string) =>
      post<StudentIdentity>(`${base}/identify`, { wcode }),
    onSuccess: (data) => {
      setIdentifyError(null)
      setIdentifiedStudent(data)
    },
    onError: (err) => {
      setIdentifyError(studentProblemCopy(err, 'Could not continue. Ask your teacher for help'))
    },
  })

  function identifyStudent(wcode: string) {
    identifyMutation.mutate(wcode.trim().toUpperCase())
  }

  const checkInMutation = useMutation({
    mutationFn: () => post<PublicCheckIn>(`${base}/scan`),
    onSuccess: (data) => {
      setCheckInError(null)
      setLastResult(data)
      if (data.points) setSettle({ value: data.points.balance, at: Date.now() })
      void queryClient.invalidateQueries({ queryKey: bagKey })
      void queryClient.invalidateQueries({ queryKey: catalogueKey })
    },
    onError: (err) => {
      setCheckInError(studentProblemCopy(err, 'Could not continue. Try again'))
    },
  })

  // The one Balance. A mutation settle wins until a snapshot fetched after
  // it lands; otherwise the freshest snapshot field in precedence order;
  // the identify/restore response is the floor before any snapshot lands.
  const snapAt = Math.max(catalogue.dataUpdatedAt, bag.dataUpdatedAt, home.dataUpdatedAt)
  const snapBalance =
    catalogue.data?.balance ?? bag.data?.student.balance ?? home.data?.student.balance ?? student?.balance ?? 0
  const balance = settle && settle.at >= snapAt ? settle.value : snapBalance

  // The one affordability rule: the cheapest reward the student cannot yet
  // afford, judged against the live Balance (optimistic patches included).
  // The pending spend is exempt — it is already leaving the balance — and a
  // reward already in the bag (awaiting pickup) is not "next" either. The
  // server's insufficient_point flag is a fetch-time snapshot and is not
  // consulted here, so the scan arrival and the Catalogue grid always agree.
  const pendingRewardId = redeem.isPending ? redeem.variables : undefined
  const nearestReward: StudentReward | null = (() => {
    const rewards = catalogue.data?.rewards
    if (!rewards) return null
    const awaitingIds = new Set(
      (bag.data?.bag ?? [])
        .filter((row) => row.status === 'awaiting')
        .map((row) => row.reward.reward_id),
    )
    let best: StudentReward | null = null
    for (const rw of rewards) {
      if (rw.redeemed || rw.points <= balance || rw.reward_id === pendingRewardId || awaitingIds.has(rw.reward_id)) {
        continue
      }
      if (best === null || rw.points < best.points) best = rw
    }
    return best
  })()

  const you = bag.data?.you
  const scan = {
    info,
    student,
    checkedIn: lastResult !== null || you?.checked_in === true,
    earned: lastResult?.points?.awarded ?? you?.points_earned ?? 0,
    already: (lastResult?.already ?? false) || (you?.checked_in ?? false),
    lastResult,
    identify: identifyStudent,
    identifyPending: identifyMutation.isPending,
    identifyError,
    checkIn: () => checkInMutation.mutate(),
    checkInPending: checkInMutation.isPending,
    checkInError,
  }

  // What one more attended class earns (server-derived in the catalogue),
  // so Home can say "2 classes to X" and segment progress by class.
  const perClassPoints = catalogue.data?.per_class_points ?? 0

  return { catalogue, bag, home, balance, nearestReward, perClassPoints, redeem, redeemReward, cancel, scan, registerHome, unregisterHome }
}

type StudentPocket = ReturnType<typeof useStudentPocketState>

const PocketContext = createContext<StudentPocket | null>(null)

// Mounted once per pocket page (the router's PocketFrame for signed-in
// pages, the check-in route wrapper for a scan token). Every surface below
// it consumes the same instance through useStudentPocket.
export function StudentPocketProvider({ kind, children }: { kind: PocketKind; children: ReactNode }) {
  const value = useStudentPocketState(kind)
  return <PocketContext.Provider value={value}>{children}</PocketContext.Provider>
}

export function useStudentPocket(): StudentPocket {
  const pocket = useContext(PocketContext)
  if (!pocket) {
    throw new Error('useStudentPocket must be used inside StudentPocketProvider')
  }
  return pocket
}

// Registers interest in the polling Home snapshot for as long as the caller
// is mounted. Only the Home page calls this.
export function useStudentHomeInterest() {
  const { registerHome, unregisterHome } = useStudentPocket()
  useEffect(() => {
    registerHome()
    return unregisterHome
  }, [registerHome, unregisterHome])
}

// One enrolled course for the signed-in detail page: meta, every session,
// server-counted progress. Kept out of the pocket provider because the
// surfaces there are catalogue/bag/home shaped; this is one course, on demand.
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
// browser is idle, so the common tab tap is already answered. Login-only:
// the tab bar exists only on signed-in pages.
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