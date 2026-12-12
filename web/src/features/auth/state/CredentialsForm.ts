import { Notifier } from '@eleven-am/notifier'

export interface CredentialsFormState {
  email: string
  username: string
  password: string
  confirmation: string
  inviteCode: string
  error: string | null
  busy: boolean
}

class CredentialsForm extends Notifier<CredentialsFormState> {
  setEmail(email: string) {
    this.updateState({ email, error: null })
  }

  setUsername(username: string) {
    this.updateState({ username, error: null })
  }

  setPassword(password: string) {
    this.updateState({ password, error: null })
  }

  setConfirmation(confirmation: string) {
    this.updateState({ confirmation, error: null })
  }

  setInviteCode(inviteCode: string) {
    this.updateState({ inviteCode, error: null })
  }

  begin() {
    this.updateState({ busy: true, error: null })
  }

  fail(error: string) {
    this.updateState({ busy: false, error })
  }

  clear() {
    this.reset()
  }
}

export const credentialsForm = new CredentialsForm({ email: '', username: '', password: '', confirmation: '', inviteCode: '', error: null, busy: false })
export const useCredentialsFormState = credentialsForm.createStateHook()
export const useCredentialsFormActions = credentialsForm.createActionsHook('setEmail', 'setUsername', 'setPassword', 'setConfirmation', 'setInviteCode', 'begin', 'fail', 'clear')
