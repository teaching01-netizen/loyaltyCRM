// Query at the time of the action, including Radix portals outside the route.
// Inline markers belong to the state owner, not a filtered row or an input.
export function hasDraft(scope: ParentNode = document) {
  return (scope instanceof Element && scope.matches('[data-staff-dirty="true"]')) ||
    scope.querySelector('[data-staff-dirty="true"]') !== null
}
