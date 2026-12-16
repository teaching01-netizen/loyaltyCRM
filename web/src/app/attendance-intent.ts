export const loadClasses = () => import('../routes/course-classes')
export const loadRoom = () => import('../routes/room')

// Warm code only. The room snapshot must start with its SSE subscription.
// A failed speculative import leaves recovery to the router on navigation.
export function warmClasses() {
  void loadClasses().catch(() => {})
}

export function warmRoom() {
  void loadRoom().catch(() => {})
}
