import { usePayeeSheetActions, usePayeeSheetState } from '../state/sheet'

export function usePayeeSheetTarget() {
  const payeeKey = usePayeeSheetState((state) => state.payeeKey)
  const { close } = usePayeeSheetActions()
  return { payeeKey, close }
}
