import { useAccountSheetActions, useAccountSheetState } from '../state/sheet'

export function useAccountSheetTarget() {
  const accountId = useAccountSheetState((state) => state.accountId)
  const { close } = useAccountSheetActions()
  return { accountId, close }
}
