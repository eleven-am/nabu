import { useCallback, useState, type KeyboardEvent } from 'react'

type Phase = 'idle' | 'asking' | 'returning'

export function useConfirmation(onConfirm: () => void) {
  const [phase, setPhase] = useState<Phase>('idle')
  const ask = useCallback(() => setPhase('asking'), [])
  const cancel = useCallback(() => setPhase('returning'), [])
  const settle = useCallback(() => setPhase((current) => (current === 'returning' ? 'idle' : current)), [])
  const confirm = useCallback(() => {
    setPhase('returning')
    onConfirm()
  }, [onConfirm])
  const onKeyDown = useCallback((event: KeyboardEvent) => {
    if (event.key !== 'Escape') return
    event.stopPropagation()
    setPhase('returning')
  }, [])
  return { asking: phase === 'asking', refocusTrigger: phase === 'returning', ask, cancel, confirm, settle, onKeyDown }
}
