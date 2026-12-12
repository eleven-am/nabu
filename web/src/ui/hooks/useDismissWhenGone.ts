import { useEffect } from 'react'

export function useDismissWhenGone(gone: boolean, dismiss: () => void) {
  useEffect(() => {
    if (gone) dismiss()
  }, [gone, dismiss])
}
