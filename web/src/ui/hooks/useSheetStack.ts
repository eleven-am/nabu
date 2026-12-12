import { useMemo } from 'react'
import { sheetStackOrder, useRegisteredSheets } from '@/ui/sheetRegistry'

export function useSheetStack() {
  const sheets = useRegisteredSheets()
  return useMemo(
    () =>
      sheetStackOrder.flatMap((kind) => {
        const Sheet = sheets[kind]
        return Sheet ? [{ kind, Sheet }] : []
      }),
    [sheets],
  )
}
