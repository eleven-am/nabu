import { Notifier } from '@eleven-am/notifier'
import { failureOf } from '@/lib/data/operations'
import { failureText } from '@/lib/announce/failureText'
import { announceFailure, announceSuccess } from '@/lib/announce/outcome'
import { session } from '@/lib/session/session'

export interface ActionState {
  busy: boolean
  stalled: boolean
  failure: string | null
}

export const idle: ActionState = { busy: false, stalled: false, failure: null }

export type Landing = () => void | Promise<void>

type Work = () => Promise<Landing>

const stallAfterMs = 30_000
const tryAgain = 'That did not work. Try again.'

export abstract class ActionSheet<State extends ActionState> extends Notifier<State> {
  #shown = 0

  run(work: Work, fallback = tryAgain) {
    return this.#perform(work, (error) => announceFailure(error, fallback))
  }

  submit(work: Work, fallback = tryAgain) {
    return this.#perform(work, (error) => this.#mark({ failure: failureText(failureOf(error), fallback) }))
  }

  protected show(state: State) {
    this.#shown += 1
    this.state = state
  }

  async #perform(work: Work, reportFailure: (error: unknown) => void) {
    const generation = session.generation()
    const shown = this.#shown
    const current = () => session.isCurrent(generation) && shown === this.#shown
    this.#mark({ busy: true, stalled: false, failure: null })
    const stalling = setTimeout(() => {
      if (current()) this.#mark({ stalled: true })
    }, stallAfterMs)
    try {
      const land = await work()
      if (current()) await land()
    } catch (error) {
      if (current()) reportFailure(error)
    } finally {
      clearTimeout(stalling)
      if (current()) this.#mark({ busy: false, stalled: false })
    }
  }

  #mark(action: Partial<ActionState>) {
    this.state = { ...this.state, ...action }
  }
}

export abstract class SavingSheet<State extends ActionState> extends ActionSheet<State> {
  runSaying(work: () => Promise<unknown>, success: string, fallback?: string) {
    return this.run(this.#saying(work, success), fallback)
  }

  submitSaying(work: () => Promise<unknown>, success: string, fallback?: string) {
    return this.submit(this.#saying(work, success), fallback)
  }

  protected abstract afterSuccess(): void

  #saying(work: () => Promise<unknown>, success: string): Work {
    return async () => {
      await work()
      return () => {
        this.afterSuccess()
        announceSuccess(success)
      }
    }
  }
}
