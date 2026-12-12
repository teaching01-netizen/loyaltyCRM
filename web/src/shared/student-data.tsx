import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from 'react'
import { useMutation, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query'
import { useNavigate } from 'react-router-dom'
import { api, del, post } from './api/client'
import {
  expireStudentSession,
  fetchSeqFor,
  isStudent401,
  landedFetchSeq,
  onStudentGenerationChange,
  qk,
  studentFetchSeq,
  studentSessionGeneration,
  trackedStudentFetch,
} from './api/keys'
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
//
// Session isolation: signed-in query keys carry the session generation
// (keys.ts). Login/logout/401 advance it and purge the previous
// generation's queries, so a new student never reads the previous
// student's cache, and mutation callbacks captured under an old
// generation are ignored instead of corrupting the new session.
export type PocketKind = { type: 'login' } | { type: 'scan'; token: string }

// One balance selector: every candidate pairs its value with the moment
// its read *began* (its server snapshot) and when it landed. The winner is
// the eligible candidate whose read began latest — a response that lands
// last but began first is older, however fresh its dataUpdatedAt looks.
// Reads begun before a confirmed mutation are discarded (their server
// snapshot cannot include it). Ties on begunAt+updatedAt break toward the
// more authoritative source: a mutation settle, then Home, Bag, catalogue.
export type BalanceCandidate = {
  source: string
  value: number
  begunAt: number
  updatedAt?: number
}

const BALANCE_PRIORITY: Record<string, number> = { settle: 4, home: 3, bag: 2, catalogue: 1, identity: 0 }

export function selectStudentBalance(
  candidates: BalanceCandidate[],
  opts: { confirmedAt?: number | null; floor?: number | null } = {},
): number {
  const confirmedAt = opts.confirmedAt ?? null
  const eligible = candidates.filter((c) => {
    if (!Number.isFinite(c.value)) return false
    if (confirmedAt !== null && c.begunAt > 0 && c.begunAt < confirmedAt) return false
    return true
  })
  if (eligible.length === 0) return opts.floor ?? 0
  const sorted = [...eligible].sort((a, b) => {
    if (b.begunAt !== a.begunAt) return b.begunAt - a.begunAt
    const au = a.updatedAt ?? a.begunAt
    const bu = b.updatedAt ?? b.begunAt
    if (bu !== au) return bu - au
    return (BALANCE_PRIORITY[b.source] ?? 0) - (BALANCE_PRIORITY[a.source] ?? 0)
  })
  return sorted[0]!.value
}

type PendingOp = {
  opId: number
  kind: 'redeem' | 'cancel'
  rewardId?: number
  redemptionId?: number
  points: number
  gen: number
}

function useStudentPocketState(kind: PocketKind) {
  const signedIn = kind.type === 'login'
  const scanToken = kind.type === 'scan' ? kind.token : ''
  const base = signedIn ? '/student' : `/checkin/${encodeURIComponent(scanToken)}`
  const profilePath = signedIn ? '/student/bag' : `${base}/me`
  const queryClient = useQueryClient()
  const navigate = useNavigate()

  // Session generation, reactive: login/logout/expiry advance it and every
  // mounted provider re-keys immediately (and resets gen-tagged state by
  // derivation below, so no stale render can show the previous student).
  const [generation, setGeneration] = useState(studentSessionGeneration)
  const generationRef = useRef(generation)
  // Instance-local expiry latch: once THIS provider instance has expired
  // the session, its signed-in queries stay disabled until a fresh login
  // ('begin') transition -- so a provider still mounted across the redirect
  // cannot refetch under the new generation and expire in a loop. A new
  // pocket mount (the production shape) starts unlatched.
  const [expiredHere, setExpiredHere] = useState(false)
  useEffect(() => onStudentGenerationChange((reason) => {
    generationRef.current = studentSessionGeneration()
    setGeneration(studentSessionGeneration())
    if (reason === 'begin') setExpiredHere(false)
  }), [])

  const catalogueKey = qk.studentCatalogue(base, generation)
  const bagKey = qk.studentBag(base, generation)
  const homeKey = qk.studentHome(generation)
  const scope = { id: `student:${base}:${generation}` }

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

  // Scan-kind identity state, tagged with the generation that produced it:
  // after a transition the tag no longer matches and the value reads as
  // absent on the very next render, before any reset effect runs.
  const [identified, setIdentified] = useState<{ student: StudentIdentity; gen: number } | null>(null)
  const [identifyErrorState, setIdentifyErrorState] = useState<{ msg: string; gen: number } | null>(null)
  const [lastResultState, setLastResultState] = useState<{ data: PublicCheckIn; gen: number } | null>(null)
  const [checkInErrorState, setCheckInErrorState] = useState<{ msg: string; gen: number } | null>(null)
  // The last balance a mutation settle returned, with its moment and
  // generation. It wins over snapshots until a snapshot *begun* after it
  // lands, so the arrival card and optimistic settles never show a balance
  // a refetch already moved past — and an other-device spend is never
  // masked forever. Reads begun before it are discarded by the selector.
  const [settle, setSettle] = useState<{ value: number; at: number; gen: number; seq: number } | null>(null)
  const [lastRedeemed, setLastRedeemed] = useState<{ rewardId: number; gen: number } | null>(null)

  // Per-op optimistic pending list over the confirmed snapshots. Each op
  // carries only its own delta; settling removes only that op (delta
  // rollback), never a whole-snapshot restore, so a failed second redeem
  // cannot un-redeem a successful first one.
  const [pendingOps, setPendingOps] = useState<PendingOp[]>([])
  const pendingOpsRef = useRef<PendingOp[]>([])
  const opSeq = useRef(0)
  const inFlightRewards = useRef<Set<number>>(new Set())

  // Reset call-scoped refs when the generation moves under a mounted
  // provider (expiry/logout mid-flight). Render-derived state is already
  // gen-guarded; this clears the imperative bookkeeping.
  const prevGenRef = useRef(generation)
  useEffect(() => {
    if (prevGenRef.current !== generation) {
      prevGenRef.current = generation
      inFlightRewards.current.clear()
      pendingOpsRef.current = []
      setPendingOps([])
    }
  }, [generation])

  function tracked<T>(key: readonly unknown[], fn: () => Promise<T>): () => Promise<T> {
    return () => trackedStudentFetch(key, fn)
  }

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

  const identifiedStudent = identified && identified.gen === generation ? identified.student : null
  const student: StudentIdentity | null = identifiedStudent ?? restored.data?.student ?? null
  const proven = (signedIn || student !== null) && !expiredHere

  const catalogue = useQuery({
    queryKey: catalogueKey,
    queryFn: tracked(catalogueKey, () => api<StudentCatalogue>(`${base}/rewards`)),
    enabled: proven,
    retry: false,
  })

  const bag = useQuery({
    queryKey: bagKey,
    queryFn: tracked(bagKey, () => api<StudentProfile>(profilePath)),
    enabled: proven,
    retry: false,
  })

  const home = useQuery({
    queryKey: homeKey,
    queryFn: tracked(homeKey, () => api<StudentHome>('/student/me')),
    enabled: signedIn && homeWanted && !expiredHere,
    retry: false,
    // Visible-page polling only (the default pauses off-focus): one small
    // snapshot every 20s is the price of a class appearing on its own.
    refetchInterval: homeWanted ? 20_000 : false,
    refetchOnWindowFocus: homeWanted ? true : undefined,
  })

  // The one 401 expiry path (signed-in only): Home, Bag, Rewards catalogue,
  // course detail and writes all funnel here. The first 401 of a generation
  // clears the session once and replaces navigation to student login; any
  // other failure (5xx, dropped connection) is not a sign-out — no bounce,
  // the poll/gate retry carries on. Scan-kind 401s stay inline (the QR
  // token page owns its errors) and never reach this path.
  const expireSession = useCallback((generationAtError: number): boolean => {
    if (!signedIn) return false
    if (expireStudentSession(queryClient, generationAtError)) {
      setExpiredHere(true)
      navigate('/student/login', { replace: true })
      return true
    }
    return false
  }, [signedIn, queryClient, navigate])

  const catalogueError = catalogue.error
  const bagError = bag.error
  const homeError = home.error
  useEffect(() => {
    if (!signedIn) return
    if (isStudent401(catalogueError) || isStudent401(bagError) || isStudent401(homeError)) {
      expireSession(generation)
    }
  }, [signedIn, catalogueError, bagError, homeError, generation, expireSession])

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

  // Relative delta over whatever each snapshot currently shows: the
  // per-op optimistic move and the per-op rollback are the same lever in
  // opposite directions, so concurrent ops compose arithmetically.
  function shiftBalances(delta: number) {
    if (delta === 0) return
    queryClient.setQueryData<StudentCatalogue>(catalogueKey, (old) =>
      old ? { ...old, balance: old.balance + delta } : old,
    )
    queryClient.setQueryData<StudentProfile>(bagKey, (old) =>
      old ? { ...old, student: { ...old.student, balance: old.student.balance + delta } } : old,
    )
    queryClient.setQueryData<StudentHome>(homeKey, (old) =>
      old ? { ...old, student: { ...old.student, balance: old.student.balance + delta } } : old,
    )
  }

  function addOp(op: Omit<PendingOp, 'opId'>): PendingOp {
    const full: PendingOp = { ...op, opId: ++opSeq.current }
    pendingOpsRef.current = [...pendingOpsRef.current, full]
    setPendingOps(pendingOpsRef.current)
    return full
  }
  function removeOp(opId: number) {
    if (!pendingOpsRef.current.some((o) => o.opId === opId)) return
    pendingOpsRef.current = pendingOpsRef.current.filter((o) => o.opId !== opId)
    setPendingOps(pendingOpsRef.current)
  }
  function remainingDelta(excludeOpId: number, gen: number): number {
    return pendingOpsRef.current
      .filter((o) => o.opId !== excludeOpId && o.gen === gen)
      .reduce((sum, o) => sum + (o.kind === 'redeem' ? -o.points : o.points), 0)
  }
  function pendingAfter(excludeOpId: number, gen: number): boolean {
    return pendingOpsRef.current.some((o) => o.opId !== excludeOpId && o.gen === gen)
  }
  // After the queue drains, reconcile every surface from the server in one
  // invalidation round; mid-queue refetches would overwrite optimistic
  // state for ops still in flight.
  function reconcileAfterDrain(excludeOpId: number, gen: number) {
    if (gen !== studentSessionGeneration()) return
    if (pendingAfter(excludeOpId, gen)) return
    void queryClient.invalidateQueries({ queryKey: catalogueKey })
    void queryClient.invalidateQueries({ queryKey: bagKey })
    if (signedIn) void queryClient.invalidateQueries({ queryKey: homeKey })
  }

  type RedeemCtx = { op: PendingOp; gen: number }
  const redeem = useMutation({
    scope,
    mutationFn: (rewardId: number) =>
      post<{ balance: number }>(`${base}/redeem`, { reward_id: rewardId }),
    onMutate: async (rewardId): Promise<RedeemCtx> => {
      // Capture the generation synchronously, before any await: this is
      // the session that issued the spend, whatever happens while the
      // scoped mutationFn waits its turn or flies.
      const gen = generationRef.current
      await queryClient.cancelQueries({ queryKey: catalogueKey })
      if (gen !== studentSessionGeneration()) {
        return { op: { opId: -1, kind: 'redeem', rewardId, points: 0, gen }, gen }
      }
      const live = queryClient.getQueryData<StudentCatalogue>(catalogueKey)
      const reward = live?.rewards.find((r) => r.reward_id === rewardId)
      const points = reward?.points ?? 0
      const op = addOp({ kind: 'redeem', rewardId, points, gen })
      // Balance moves now; the row's redeemed flag flips only on success,
      // so the pending row stays put with its spinner meanwhile.
      if (reward) shiftBalances(-points)
      return { op, gen }
    },
    onSuccess: (data, rewardId, ctx) => {
      if (!ctx || ctx.gen !== studentSessionGeneration()) return
      const adjusted = data.balance + remainingDelta(ctx.op.opId, ctx.gen)
      setSettle({ value: adjusted, at: Date.now(), gen: ctx.gen, seq: studentFetchSeq() })
      applyBalance(adjusted)
      setLastRedeemed({ rewardId, gen: ctx.gen })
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
      removeOp(ctx.op.opId)
      reconcileAfterDrain(ctx.op.opId, ctx.gen)
    },
    onError: (err, _id, ctx) => {
      if (!ctx || ctx.gen !== studentSessionGeneration()) return
      removeOp(ctx.op.opId)
      if (signedIn && isStudent401(err)) {
        expireSession(ctx.gen)
        return
      }
      // Remove only this op: refund its delta, leave every other op's
      // optimistic state (and confirmed flags) exactly as they are.
      shiftBalances(ctx.op.points)
      reconcileAfterDrain(ctx.op.opId, ctx.gen)
    },
    onSettled: (_data, _err, rewardId, ctx) => {
      inFlightRewards.current.delete(rewardId)
      if (ctx?.op) removeOp(ctx.op.opId)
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

  type CancelCtx = { op: PendingOp; gen: number; rowIndex: number }
  const cancel = useMutation({
    scope,
    mutationFn: (row: StudentBagRow) =>
      del<{ balance: number }>(`${base}/redemptions/${row.redemption_id}`),
    onMutate: async (row): Promise<CancelCtx> => {
      const gen = generationRef.current
      await queryClient.cancelQueries({ queryKey: bagKey })
      const live = queryClient.getQueryData<StudentProfile>(bagKey)
      const rowIndex = live ? live.bag.findIndex((r) => r.redemption_id === row.redemption_id) : -1
      const op = addOp({ kind: 'cancel', redemptionId: row.redemption_id, points: row.points, gen })
      if (gen === studentSessionGeneration() && live) {
        queryClient.setQueryData<StudentProfile>(bagKey, {
          ...live,
          bag: live.bag.filter((r) => r.redemption_id !== row.redemption_id),
        })
        shiftBalances(row.points)
      }
      return { op, gen, rowIndex }
    },
    onSuccess: (data, row, ctx) => {
      if (!ctx || ctx.gen !== studentSessionGeneration()) return
      const adjusted = data.balance + remainingDelta(ctx.op.opId, ctx.gen)
      setSettle({ value: adjusted, at: Date.now(), gen: ctx.gen, seq: studentFetchSeq() })
      applyBalance(adjusted)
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
      removeOp(ctx.op.opId)
      reconcileAfterDrain(ctx.op.opId, ctx.gen)
      snackbar.show('Reservation cancelled · points refunded', {
        label: 'Undo',
        onAction: () => redeemReward(row.reward.reward_id, { fromUndo: true }),
      })
    },
    onError: (err, row, ctx) => {
      if (!ctx || ctx.gen !== studentSessionGeneration()) return
      removeOp(ctx.op.opId)
      if (signedIn && isStudent401(err)) {
        expireSession(ctx.gen)
        return
      }
      // Reinsert only this op's row (where it was) and refund only its
      // delta; other ops and rows are untouched.
      queryClient.setQueryData<StudentProfile>(bagKey, (old) => {
        if (!old || old.bag.some((r) => r.redemption_id === row.redemption_id)) return old
        const bagRows = [...old.bag]
        const at = ctx.rowIndex >= 0 ? Math.min(ctx.rowIndex, bagRows.length) : bagRows.length
        bagRows.splice(at, 0, row)
        return { ...old, bag: bagRows }
      })
      shiftBalances(-row.points)
      reconcileAfterDrain(ctx.op.opId, ctx.gen)
    },
    onSettled: (_data, _err, _row, ctx) => {
      if (ctx?.op) removeOp(ctx.op.opId)
    },
  })

  function cancelRedemption(row: StudentBagRow) {
    cancel.mutate(row)
  }

  const identifyCallGen = useRef(0)
  const identifyMutation = useMutation({
    mutationFn: (wcode: string) => {
      identifyCallGen.current = generationRef.current
      return post<StudentIdentity>(`${base}/identify`, { wcode })
    },
    onSuccess: (data) => {
      if (identifyCallGen.current !== studentSessionGeneration()) return
      setIdentifyErrorState(null)
      setIdentified({ student: data, gen: studentSessionGeneration() })
    },
    onError: (err) => {
      if (identifyCallGen.current !== studentSessionGeneration()) return
      setIdentifyErrorState({
        msg: studentProblemCopy(err, 'Could not continue. Ask your teacher for help'),
        gen: studentSessionGeneration(),
      })
    },
  })

  function identifyStudent(wcode: string) {
    identifyMutation.mutate(wcode.trim().toUpperCase())
  }

  const checkInCallGen = useRef(0)
  const checkInMutation = useMutation({
    mutationFn: () => {
      checkInCallGen.current = generationRef.current
      return post<PublicCheckIn>(`${base}/scan`)
    },
    onSuccess: (data) => {
      if (checkInCallGen.current !== studentSessionGeneration()) return
      setCheckInErrorState(null)
      setLastResultState({ data, gen: studentSessionGeneration() })
      if (data.points) {
        setSettle({ value: data.points.balance, at: Date.now(), gen: studentSessionGeneration(), seq: studentFetchSeq() })
      }
      void queryClient.invalidateQueries({ queryKey: bagKey })
      void queryClient.invalidateQueries({ queryKey: catalogueKey })
    },
    onError: (err) => {
      if (checkInCallGen.current !== studentSessionGeneration()) return
      setCheckInErrorState({
        msg: studentProblemCopy(err, 'Could not continue. Try again'),
        gen: studentSessionGeneration(),
      })
    },
  })

  // The one Balance, via the one selector. Candidates come only from this
  // generation's keys; Home counts only for the signed-in kind (the scan
  // kind's Home query is disabled and must never contribute); the
  // identify/restore identity is the floor before any snapshot lands.
  const settleLive = settle && settle.gen === generation ? settle : null
  const candidates: BalanceCandidate[] = []
  // Freshness is the fetch-start sequence of the read that produced each
  // payload (landed object identity, falling back to the latest fetch
  // begun for that key after an optimistic patch minted a new object).
  // Sequences are a total order: no two reads share one, no clock ties.
  if (catalogue.data) {
    candidates.push({
      source: 'catalogue',
      value: catalogue.data.balance,
      begunAt: landedFetchSeq(catalogue.data) || fetchSeqFor(catalogueKey),
      updatedAt: catalogue.dataUpdatedAt,
    })
  }
  if (bag.data) {
    candidates.push({
      source: 'bag',
      value: bag.data.student.balance,
      begunAt: landedFetchSeq(bag.data) || fetchSeqFor(bagKey),
      updatedAt: bag.dataUpdatedAt,
    })
  }
  if (signedIn && home.data) {
    candidates.push({
      source: 'home',
      value: home.data.student.balance,
      begunAt: landedFetchSeq(home.data) || fetchSeqFor(homeKey),
      updatedAt: home.dataUpdatedAt,
    })
  }
  if (settleLive) {
    candidates.push({ source: 'settle', value: settleLive.value, begunAt: settleLive.seq, updatedAt: settleLive.at })
  }
  const balance = selectStudentBalance(candidates, {
    confirmedAt: settleLive ? settleLive.seq : null,
    floor: student?.balance ?? null,
  })

  const livePendingOps = pendingOps.filter((o) => o.gen === generation)
  const pendingRedeemIds = livePendingOps.filter((o) => o.kind === 'redeem').map((o) => o.rewardId!)
  const pendingCancelIds = livePendingOps.filter((o) => o.kind === 'cancel').map((o) => o.redemptionId!)

  // The one affordability rule: the cheapest reward the student cannot yet
  // afford, judged against the live Balance (optimistic patches included).
  // Pending spends are exempt — they are already leaving the balance — and a
  // reward already in the bag (awaiting pickup) is not "next" either. The
  // server's insufficient_point flag is a fetch-time snapshot and is not
  // consulted here, so the scan arrival and the Catalogue grid always agree.
  const pendingRewardSet = new Set(pendingRedeemIds)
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
      if (rw.redeemed || rw.points <= balance || pendingRewardSet.has(rw.reward_id) || awaitingIds.has(rw.reward_id)) {
        continue
      }
      if (best === null || rw.points < best.points) best = rw
    }
    return best
  })()

  const you = bag.data?.you
  const lastResult = lastResultState && lastResultState.gen === generation ? lastResultState.data : null
  const scan = {
    info,
    student,
    checkedIn: lastResult !== null || you?.checked_in === true,
    earned: lastResult?.points?.awarded ?? you?.points_earned ?? 0,
    already: (lastResult?.already ?? false) || (you?.checked_in ?? false),
    lastResult,
    identify: identifyStudent,
    identifyPending: identifyMutation.isPending,
    identifyError: identifyErrorState && identifyErrorState.gen === generation ? identifyErrorState.msg : null,
    checkIn: () => checkInMutation.mutate(),
    checkInPending: checkInMutation.isPending,
    checkInError: checkInErrorState && checkInErrorState.gen === generation ? checkInErrorState.msg : null,
  }

  // What one more attended class earns (server-derived in the catalogue),
  // so Home can say "2 classes to X" and segment progress by class.
  const perClassPoints = catalogue.data?.per_class_points ?? 0

  return {
    catalogue,
    bag,
    home,
    balance,
    nearestReward,
    perClassPoints,
    redeem,
    redeemReward,
    cancel,
    cancelRedemption,
    pendingRedeemIds,
    pendingCancelIds,
    lastRedeemedRewardId: lastRedeemed && lastRedeemed.gen === generation ? lastRedeemed.rewardId : undefined,
    signedIn,
    scan,
    registerHome,
    unregisterHome,
  }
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
// Generation-scoped like every signed-in read, and a 401 here takes the
// same unified expiry path as Home/Bag/Rewards (deep links included).
export function useStudentCourseDetail(courseId: number) {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const [generation, setGeneration] = useState(studentSessionGeneration)
  const [expiredHere, setExpiredHere] = useState(false)
  useEffect(() => onStudentGenerationChange((reason) => {
    setGeneration(studentSessionGeneration())
    if (reason === 'begin') setExpiredHere(false)
  }), [])
  const queryKey = qk.studentCourse(courseId, generation)
  const detail = useQuery({
    queryKey,
    queryFn: () => trackedStudentFetch(queryKey, () => api<StudentCourseDetail>(`/student/courses/${courseId}`)),
    enabled: courseId > 0 && !expiredHere,
    retry: false,
  })
  const detailError = detail.error
  useEffect(() => {
    if (isStudent401(detailError) && expireStudentSession(queryClient, generation)) {
      setExpiredHere(true)
      navigate('/student/login', { replace: true })
    }
  }, [detailError, generation, queryClient, navigate])
  return detail
}

// Tab prefetch. The pocket's three tabs are its whole navigation, and a tap
// that lands on a skeleton feels slow even when the request is fast. These
// warm the same TanStack cache the tabs read (30s staleTime makes warming
// safe): on pointer-down, and -- for rewards/bag -- once from Home when the
// browser is idle, so the common tab tap is already answered. Login-only:
// the tab bar exists only on signed-in pages. Every prefetch is scoped to
// the current session generation, so warming can never resurrect a
// previous student's snapshot.
export function prefetchStudentHome(client: QueryClient) {
  const queryKey = qk.studentHome()
  void client.prefetchQuery({
    queryKey,
    queryFn: () => trackedStudentFetch(queryKey, () => api<StudentHome>('/student/me')),
  })
}

export function prefetchStudentCatalogue(client: QueryClient) {
  const queryKey = qk.studentCatalogue('/student')
  void client.prefetchQuery({
    queryKey,
    queryFn: () => trackedStudentFetch(queryKey, () => api<StudentCatalogue>('/student/rewards')),
  })
}

export function prefetchStudentBag(client: QueryClient) {
  const queryKey = qk.studentBag('/student')
  void client.prefetchQuery({
    queryKey,
    queryFn: () => trackedStudentFetch(queryKey, () => api<StudentProfile>('/student/bag')),
  })
}

export function prefetchStudentCourse(client: QueryClient, courseId: number) {
  const queryKey = qk.studentCourse(courseId)
  void client.prefetchQuery({
    queryKey,
    queryFn: () => trackedStudentFetch(queryKey, () => api<StudentCourseDetail>(`/student/courses/${courseId}`)),
  })
}

// Once Home has its snapshot, warm the other two tabs during idle time. The
// payloads are small (image URLs, not images) and the 30s staleTime bounds
// any waste when the student never taps.
export function useStudentTabPrefetch(enabled: boolean) {
  const queryClient = useQueryClient()
  const [generation, setGeneration] = useState(studentSessionGeneration)
  useEffect(() => onStudentGenerationChange(() => setGeneration(studentSessionGeneration())), [])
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
  }, [enabled, queryClient, generation])
}