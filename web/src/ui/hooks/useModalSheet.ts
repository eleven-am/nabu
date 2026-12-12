import { useCallback } from 'react'
import { useExitTransition } from './useExitTransition'
import { useFocusTrap } from './useFocusTrap'

export function useModalSheet(open: boolean, onClose: () => void, dismissible: boolean) {
  const { closing, onAnimationEnd, requestClose: startClosing } = useExitTransition(open, onClose)
  const requestClose = useCallback(() => {
    if (dismissible) startClosing()
  }, [dismissible, startClosing])
  const { holdFocus, onKeyDown } = useFocusTrap(requestClose)

  return { closing, onAnimationEnd, requestClose, holdFocus, onKeyDown }
}
