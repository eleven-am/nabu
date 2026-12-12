import { useSheetStack } from './hooks/useSheetStack'

export function SheetHost() {
  const stack = useSheetStack()
  return (
    <>
      {stack.map(({ kind, Sheet }) => (
        <Sheet key={kind} />
      ))}
    </>
  )
}
