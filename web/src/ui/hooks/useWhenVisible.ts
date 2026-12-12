import { useCallback } from 'react'

export function useWhenVisible(onVisible: () => void, enabled: boolean) {
  return useCallback(
    (node: HTMLElement | null) => {
      if (!node || !enabled) return
      const observer = new IntersectionObserver((entries) => {
        if (entries.some((entry) => entry.isIntersecting)) onVisible()
      }, { rootMargin: '600px 0px' })
      observer.observe(node)
      return () => observer.disconnect()
    },
    [onVisible, enabled],
  )
}
