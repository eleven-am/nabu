type Listener = () => void

const listeners = new Set<Listener>()
let reported = 0

export function unauthorizedReports() {
  return reported
}

export function onUnauthorized(listener: Listener) {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

export function reportUnauthorized() {
  reported += 1
  for (const listener of listeners) listener()
}
