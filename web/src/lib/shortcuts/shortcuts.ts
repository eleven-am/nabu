function isTyping(target: EventTarget | null) {
  return target instanceof HTMLElement && (target.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName))
}

export function installShortcuts(root: Document) {
  root.addEventListener('keydown', (event) => {
    if (event.key !== '/' || event.metaKey || event.ctrlKey || event.altKey || isTyping(event.target)) return
    const search = root.querySelector<HTMLInputElement>('[data-shortcut="search"]')
    if (!search) return
    event.preventDefault()
    search.focus()
  })
}
