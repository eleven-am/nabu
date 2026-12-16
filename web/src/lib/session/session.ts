import { Notifier } from '@eleven-am/notifier'
import { CancelledError } from '@tanstack/react-query'
import type { Role, SetupStatus } from '@/lib/contract/types'
import { forgetBootstrap, loadBootstrap } from '@/lib/data/queries'
import { DataError, failureOf, retryDelayOf, type DataFailure } from '@/lib/golem/failures'
import { golem, queryClient } from '@/lib/golem/client'
import * as sessionHttp from '@/lib/golem/sessionHttp'
import { onUnauthorized } from '@/lib/golem/unauthorized'
import { gateRecovered, reloadForGate } from './gate'
import { leaveTo } from './navigation'

export interface SessionViewer {
  username: string
  role: Role
}

export interface SessionScoped {
  reset(): void
}

export interface SessionState {
  status: 'unknown' | 'signedIn' | 'signedOut' | 'expired' | 'unreachable'
  viewer: SessionViewer | null
}

type SessionEnding = 'signedOut' | 'expired'

export type SignOutOutcome = 'signedOut' | 'handedToProvider'

const SESSION_ENDINGS_CHANNEL = 'nabu-session-endings'

function isSessionEnding(message: unknown): message is SessionEnding {
  return message === 'signedOut' || message === 'expired'
}

const UNREACHABLE_KINDS: ReadonlySet<DataFailure['kind']> = new Set(['rateLimited', 'network'])

class SessionNotifier extends Notifier<SessionState> {
  private principal = 0
  private readonly scoped = new Set<SessionScoped>()
  private recheck: ReturnType<typeof setTimeout> | null = null
  private unreachableAttempts = 0
  private resolving: Promise<SessionState> | null = null
  private leaving = false
  private setup: SetupStatus | null = null
  private cacheGeneration = 0
  private cacheDiscard: Promise<void> = Promise.resolve()
  private readonly endings = new BroadcastChannel(SESSION_ENDINGS_CHANNEL)

  constructor(initial: SessionState) {
    super(initial)
    this.endings.onmessage = (event: MessageEvent<unknown>) => {
      if (isSessionEnding(event.data)) void this.end(event.data)
    }
  }

  resolve(): Promise<SessionState> {
    if (this.state.status === 'signedIn' || this.state.status === 'unreachable') return Promise.resolve(this.state)
    if (this.resolving === null) {
      const resolving = this.check()
      this.resolving = resolving
      void resolving.then(
        () => this.forgetResolving(resolving),
        () => this.forgetResolving(resolving),
      )
    }
    return this.resolving
  }

  private forgetResolving(resolving: Promise<SessionState>) {
    if (this.resolving === resolving) this.resolving = null
  }

  private async check(): Promise<SessionState> {
    const cacheGeneration = this.cacheGeneration
    try {
      const viewer = await this.fetchViewer()
      if (viewer) this.enter(viewer)
      else this.settle(this.state.status === 'expired' ? 'expired' : 'signedOut')
    } catch (error) {
      if (error instanceof CancelledError && cacheGeneration !== this.cacheGeneration) {
        await this.cacheDiscard
        return this.check()
      }
      if (!UNREACHABLE_KINDS.has(failureOf(error).kind)) throw error
      this.awaitServer(error)
    }
    return this.state
  }

  async signIn(username: string, password: string) {
    await sessionHttp.signIn(username, password)
    await this.establish()
  }

  async signUp(email: string, username: string, password: string, inviteCode: string | null) {
    await sessionHttp.signUp(email, username, password, inviteCode)
    await this.establish()
  }

  async signOut(): Promise<SignOutOutcome> {
    if (this.setup?.authMode === 'oidc') return this.signOutOfOidc(this.setup)
    if (this.setup !== null && this.setup.authMode !== 'builtin') return this.signOutThroughGateway(this.setup)
    await sessionHttp.signOut()
    await this.leave('signedOut')
    this.endings.postMessage('signedOut' satisfies SessionEnding)
    return 'signedOut'
  }

  async expire() {
    if (this.setup?.authMode === 'proxy' && this.state.status === 'signedIn' && reloadForGate()) return
    if (await this.end('expired')) this.endings.postMessage('expired' satisfies SessionEnding)
  }

  current() {
    return this.state
  }

  dispose() {
    this.endings.close()
    this.cancelRecheck()
  }

  generation() {
    return this.principal
  }

  isCurrent(generation: number) {
    return generation === this.principal
  }

  scope(store: SessionScoped) {
    this.scoped.add(store)
  }

  private async signOutOfOidc(setup: SetupStatus): Promise<SignOutOutcome> {
    const location = await sessionHttp.endProviderSession(setup.signOutUrl ?? '/')
    this.endings.postMessage('signedOut' satisfies SessionEnding)
    leaveTo(location)
    return 'handedToProvider'
  }

  private signOutThroughGateway(setup: SetupStatus): SignOutOutcome {
    this.endings.postMessage('signedOut' satisfies SessionEnding)
    leaveTo(setup.signOutUrl ?? '/')
    return 'handedToProvider'
  }

  private async end(status: SessionEnding) {
    if (this.state.status !== 'signedIn' || this.leaving) return false
    await this.leave(status)
    return true
  }

  private async establish() {
    await this.discardCache()
    const viewer = await this.fetchViewer()
    if (!viewer) throw new DataError({ kind: 'unknown' })
    this.enter(viewer)
  }

  private async fetchViewer(): Promise<SessionViewer | null> {
    try {
      const { setup, viewer } = await loadBootstrap()
      this.setup = setup
      return viewer?.username && viewer.role ? { username: viewer.username, role: viewer.role } : null
    } catch (error) {
      if (failureOf(error).kind === 'unauthorized') return null
      throw error
    }
  }

  private enter(viewer: SessionViewer) {
    gateRecovered()
    this.reached()
    this.updateState({ status: 'signedIn', viewer })
  }

  private settle(status: SessionEnding) {
    this.reached()
    this.updateState({ status, viewer: null })
  }

  private async leave(status: SessionEnding) {
    this.leaving = true
    try {
      this.principal += 1
      forgetBootstrap()
      for (const store of this.scoped) store.reset()
      await this.discardCache()
      this.settle(status)
    } finally {
      this.leaving = false
    }
  }

  private awaitServer(error: unknown) {
    this.cancelRecheck()
    const delay = retryDelayOf(this.unreachableAttempts, error)
    this.unreachableAttempts += 1
    this.recheck = setTimeout(() => {
      this.recheck = null
      this.updateState({ status: 'unknown', viewer: null })
    }, delay)
    this.updateState({ status: 'unreachable', viewer: null })
  }

  private reached() {
    this.cancelRecheck()
    this.unreachableAttempts = 0
  }

  private cancelRecheck() {
    if (this.recheck !== null) clearTimeout(this.recheck)
    this.recheck = null
  }

  private discardCache() {
    this.cacheGeneration += 1
    this.cacheDiscard = this.clearCache()
    return this.cacheDiscard
  }

  private async clearCache() {
    await golem.resetSession()
    queryClient.clear()
    this.resolving = null
  }
}

export const session = new SessionNotifier({ status: 'unknown', viewer: null })
export const useSessionState = session.createStateHook()
export const useSessionActions = session.createActionsHook('signIn', 'signUp', 'signOut', 'expire')

onUnauthorized(() => void session.expire())
