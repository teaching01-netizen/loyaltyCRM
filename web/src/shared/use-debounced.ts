import { useEffect, useState } from 'react'

// The value a search fetch should use: the typed text settles first, so
// a request fires once per pause, not once per keystroke. The input's
// own echo stays immediate; only the query waits. First render passes
// the value straight through.
export function useDebouncedValue<T>(value: T, delayMs = 200): T {
  const [debounced, setDebounced] = useState(value)
  useEffect(() => {
    const timer = setTimeout(() => setDebounced(value), delayMs)
    return () => clearTimeout(timer)
  }, [value, delayMs])
  return debounced
}
