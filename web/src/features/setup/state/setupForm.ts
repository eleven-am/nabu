import { Notifier } from '@eleven-am/notifier'
import type { MailSecurity } from '@/lib/contract/types'

export interface SetupFormState {
  email: string
  username: string
  password: string
  confirmation: string
  appId: string
  pem: string
  host: string
  port: string
  security: MailSecurity
  smtpUser: string
  smtpPassword: string
  fromAddress: string
  error: string | null
  busy: boolean
}

type Editable = Omit<SetupFormState, 'error' | 'busy'>

class SetupForm extends Notifier<SetupFormState> {
  edit(patch: Partial<Editable>) {
    this.updateState({ ...patch, error: null })
  }

  begin() {
    this.updateState({ busy: true, error: null })
  }

  fail(error: string) {
    this.updateState({ busy: false, error })
  }

  done() {
    this.updateState({ busy: false, error: null, password: '', confirmation: '', smtpPassword: '', pem: '' })
  }
}

export const setupForm = new SetupForm({
  email: '',
  username: '',
  password: '',
  confirmation: '',
  appId: '',
  pem: '',
  host: '',
  port: '587',
  security: 'starttls',
  smtpUser: '',
  smtpPassword: '',
  fromAddress: '',
  error: null,
  busy: false,
})
export const useSetupFormState = setupForm.createStateHook()
export const useSetupFormActions = setupForm.createActionsHook('edit', 'begin', 'fail', 'done')
