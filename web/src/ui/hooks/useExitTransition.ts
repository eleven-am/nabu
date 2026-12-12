import { useCallback, useState } from 'react'
import { prefersReducedMotion } from '@/ui/motion/reducedMotion'

export function useExitTransition(open: boolean, onClose: () => void) {
  const [closing, setClosing] = useState(false)
  const [shownOpen, setShownOpen] = useState(open)

  if (shownOpen !== open) {
    setShownOpen(open)
    if (!open) setClosing(false)
  }

  const requestClose = useCallback(() => {
    if (prefersReducedMotion()) onClose()
    else setClosing(true)
  }, [onClose])

  const onAnimationEnd = useCallback(
    (event: React.AnimationEvent) => {
      if (closing && event.target === event.currentTarget) onClose()
    },
    [closing, onClose],
  )

  return { closing, requestClose, onAnimationEnd }
}
