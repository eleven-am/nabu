import type { ReactNode } from 'react'
import { SEARCH_TEXT_LIMIT } from '@/lib/routing/search'
import { TextInput } from './Field'

function publishHeight(bar: HTMLDivElement) {
  const root = document.documentElement
  const observer = new ResizeObserver(() => root.style.setProperty('--search-bar-h', `${bar.offsetHeight}px`))
  observer.observe(bar)
  return () => {
    observer.disconnect()
    root.style.removeProperty('--search-bar-h')
  }
}

export function SearchBar({ value, onChange, placeholder, action, children }: { value: string; onChange: (value: string) => void; placeholder: string; action?: ReactNode; children?: ReactNode }) {
  return (
    <div ref={publishHeight} className="sticky top-[calc(var(--header-h)+env(safe-area-inset-top))] z-20 -mx-6 mb-8 bg-paper/95 px-6 py-3 backdrop-blur-md md:-mx-10 md:px-10">
      <div className="flex items-center gap-4">
        <TextInput value={value} onChange={(event) => onChange(event.target.value)} maxLength={SEARCH_TEXT_LIMIT} placeholder={placeholder} aria-label={placeholder} data-shortcut="search" className="flex-1" />
        {action}
      </div>
      {children}
    </div>
  )
}
