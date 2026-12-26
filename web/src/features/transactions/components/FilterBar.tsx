import { Segmented } from '@/ui/Segmented'
import { SearchBar } from '@/ui/SearchBar'
import { Select, TextInput } from '@/ui/Field'
import { AmountInput } from '@/ui/AmountInput'
import { Button } from '@/ui/Button'
import { uncategorized, type CategoryOption } from '@/features/categories/catalogue'
import type { Option } from '../data/mappers'
import type { FilterChip, TransactionSearch } from '../data/search'

interface FilterBarProps {
  search: TransactionSearch
  query: string
  searching: boolean
  onSearch: (text: string) => void
  accounts: Option[]
  categories: CategoryOption[]
  filterCount: number
  chips: FilterChip[]
  panelOpen: boolean
  onTogglePanel: () => void
  onChange: <K extends keyof TransactionSearch>(key: K, value: TransactionSearch[K] | '') => void
  onClear: () => void
  onRemove: (keys: (keyof TransactionSearch)[]) => void
}

const directions = [
  { value: 'all', label: 'All' },
  { value: 'debit', label: 'Out' },
  { value: 'credit', label: 'In' },
] as const

function DateFilterInput({ label, value, onCommit }: { label: string; value: string | undefined; onCommit: (date: string) => void }) {
  const date = value ?? ''
  return (
    <TextInput
      key={date}
      type="date"
      max="9999-12-31"
      aria-label={label}
      defaultValue={date}
      onBlur={({ currentTarget: input }) => {
        if (!input.validity.valid) {
          input.value = date
          return
        }
        if (input.value !== date) onCommit(input.value)
      }}
      className="text-[13px]"
    />
  )
}

export function FilterBar({ search, query, searching, onSearch, accounts, categories, filterCount, chips, panelOpen, onTogglePanel, onChange, onClear, onRemove }: FilterBarProps) {
  return (
    <SearchBar
      value={query}
      onChange={onSearch}
      placeholder="Search payees and descriptions"
      action={
        <Button tone="text" onClick={onTogglePanel} aria-expanded={panelOpen} data-active={panelOpen || filterCount > 0} className="shrink-0 data-[active=true]:text-ink">
          Filters{filterCount > 0 ? ` · ${filterCount}` : ''}
        </Button>
      }
    >
      {searching ? (
        <p role="status" className="mt-2 text-[12px] text-ink-3">
          Searching…
        </p>
      ) : null}
      {chips.length > 0 ? (
        <ul aria-label="Active filters" className="mt-3 flex flex-wrap gap-2">
          {chips.map((chip) => (
            <li key={chip.clears.join('-')}>
              <button type="button" onClick={() => onRemove(chip.clears)} aria-label={`Remove filter: ${chip.label}`} className="inline-flex items-center gap-2 rounded-full border border-line px-3 py-1 text-[12px] text-ink-2 transition-colors hover:border-ink/30 hover:text-ink">
                {chip.label}
                <span aria-hidden className="text-ink-3">✕</span>
              </button>
            </li>
          ))}
        </ul>
      ) : null}
      {panelOpen ? (
        <div className="rise mt-6 grid max-h-[60dvh] grid-cols-1 gap-6 overflow-y-auto pb-3 sm:grid-cols-2 lg:grid-cols-4">
          <div className="sm:col-span-2 lg:col-span-4">
            <Segmented label="Direction" options={[...directions]} value={search.direction ?? 'all'} onChange={(value) => onChange('direction', value === 'all' ? '' : value)} />
          </div>
          <Select aria-label="Account" value={search.account ?? ''} onChange={(event) => onChange('account', event.target.value)} className="text-[13px]">
            <option value="">All accounts</option>
            {accounts.map((account) => (
              <option key={account.id} value={account.id}>
                {account.label}
              </option>
            ))}
          </Select>
          <Select aria-label="Category" value={search.category ?? ''} onChange={(event) => onChange('category', event.target.value)} className="text-[13px]">
            <option value="">Any category</option>
            <option value="none">{uncategorized.name}</option>
            {categories.map((category) => (
              <option key={category.id} value={category.id}>
                {category.name}
              </option>
            ))}
          </Select>
          <div className="flex gap-4">
            <DateFilterInput label="From" value={search.from} onCommit={(date) => onChange('from', date)} />
            <DateFilterInput label="To" value={search.to} onCommit={(date) => onChange('to', date)} />
          </div>
          <div className="flex gap-4">
            <AmountInput label="Minimum amount" placeholder="Min" value={search.min} onCommit={(amount) => onChange('min', amount)} className="text-[13px]" />
            <AmountInput label="Maximum amount" placeholder="Max" value={search.max} onCommit={(amount) => onChange('max', amount)} className="text-[13px]" />
          </div>
          {filterCount > 0 ? (
            <Button tone="text" onClick={onClear} className="justify-self-start sm:col-span-2 lg:col-span-4">
              Clear filters
            </Button>
          ) : null}
        </div>
      ) : null}
    </SearchBar>
  )
}
