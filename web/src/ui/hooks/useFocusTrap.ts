import { useCallback, type KeyboardEvent } from 'react'

const focusable = 'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'

function reachableIn(container: HTMLElement) {
  return [...container.querySelectorAll<HTMLElement>(focusable)].filter((element) => element.checkVisibility?.() ?? true)
}

function focusWasDropped() {
  return document.activeElement === null || document.activeElement === document.body
}

function holdFocus(layer: HTMLElement | null) {
  if (!layer) return undefined
  const opener = document.activeElement instanceof HTMLElement ? document.activeElement : null
  if (!layer.contains(document.activeElement)) layer.focus()
  const recoverDroppedFocus = new MutationObserver(() => {
    if (focusWasDropped()) layer.focus()
  })
  recoverDroppedFocus.observe(layer, { childList: true, subtree: true })
  return () => {
    recoverDroppedFocus.disconnect()
    if (opener?.isConnected) opener.focus()
  }
}

function keepTabInside(event: KeyboardEvent<HTMLElement>, layer: HTMLElement) {
  const reachable = reachableIn(layer)
  const first = reachable[0]
  const last = reachable[reachable.length - 1]
  if (!first || !last) {
    event.preventDefault()
    return
  }
  const active = document.activeElement
  if (event.shiftKey && (active === first || active === layer)) {
    event.preventDefault()
    last.focus()
  } else if (!event.shiftKey && active === last) {
    event.preventDefault()
    first.focus()
  }
}

export function useFocusTrap(onEscape: () => void) {
  const onKeyDown = useCallback(
    (event: KeyboardEvent<HTMLElement>) => {
      if (event.key === 'Escape') {
        event.preventDefault()
        onEscape()
      } else if (event.key === 'Tab') {
        keepTabInside(event, event.currentTarget)
      }
    },
    [onEscape],
  )

  return { holdFocus, onKeyDown }
}
