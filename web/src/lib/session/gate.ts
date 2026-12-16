import { reloadPage } from './navigation'

const RELOAD_ATTEMPTED = 'nabu-gate-reload-attempted'

export function reloadForGate() {
  if (window.sessionStorage.getItem(RELOAD_ATTEMPTED) !== null) return false
  window.sessionStorage.setItem(RELOAD_ATTEMPTED, '1')
  reloadPage()
  return true
}

export function reloadForGateAgain() {
  window.sessionStorage.removeItem(RELOAD_ATTEMPTED)
  reloadPage()
}

export function gateRecovered() {
  window.sessionStorage.removeItem(RELOAD_ATTEMPTED)
}
