import { useSyncExternalStore } from 'react'

type Listener = () => void

function createTicker(intervalMs: number) {
  const listeners = new Set<Listener>()
  let now = Date.now()
  let timer: ReturnType<typeof setInterval> | null = null

  return {
    subscribe(listener: Listener) {
      listeners.add(listener)
      if (timer === null) {
        timer = setInterval(() => {
          now = Date.now()
          for (const each of listeners) each()
        }, intervalMs)
      }
      return () => {
        listeners.delete(listener)
        if (listeners.size === 0 && timer !== null) {
          clearInterval(timer)
          timer = null
        }
      }
    },
    getSnapshot() {
      return now
    },
  }
}

const seconds = createTicker(1000)
const minutes = createTicker(30_000)

export function useNow(precision: 'second' | 'minute' = 'minute') {
  const ticker = precision === 'second' ? seconds : minutes
  return useSyncExternalStore(ticker.subscribe, ticker.getSnapshot)
}
