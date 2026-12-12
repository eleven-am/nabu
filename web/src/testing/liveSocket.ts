import { TEST_INCARNATION } from './incarnation'

type Message = { id?: string; type: string; payload?: unknown }
type SubscribeAnswer = (id: string | undefined) => Message

const golem = { dataIncarnation: TEST_INCARNATION }

function liveSocket(answer: SubscribeAnswer) {
  return class LiveSocket {
    static readonly CONNECTING = 0
    static readonly OPEN = 1
    static readonly CLOSING = 2
    static readonly CLOSED = 3

    readonly protocol = 'graphql-transport-ws'
    readyState = LiveSocket.CONNECTING
    onopen: (() => void) | null = null
    onmessage: ((event: { data: string }) => void) | null = null
    onclose: ((event: { code: number; reason: string; wasClean: boolean }) => void) | null = null
    onerror: ((error: unknown) => void) | null = null

    constructor() {
      queueMicrotask(() => {
        this.readyState = LiveSocket.OPEN
        this.onopen?.()
      })
    }

    send(raw: string) {
      const message = JSON.parse(raw) as Message
      if (message.type === 'connection_init') this.reply({ type: 'connection_ack', payload: { golem } })
      if (message.type === 'ping') this.reply({ type: 'pong' })
      if (message.type === 'subscribe') this.reply(answer(message.id))
    }

    close(code = 1000, reason = '') {
      if (this.readyState === LiveSocket.CLOSED) return
      this.readyState = LiveSocket.CLOSED
      queueMicrotask(() => this.onclose?.({ code, reason, wasClean: true }))
    }

    private reply(message: Message) {
      queueMicrotask(() => {
        if (this.readyState === LiveSocket.OPEN) this.onmessage?.({ data: JSON.stringify(message) })
      })
    }
  }
}

export const AcknowledgingLiveSocket = liveSocket((id) => ({ id, type: 'next', payload: { data: null, extensions: { golem: { ...golem, live: true } } } }))

export class UnauthenticatedLiveSocket extends liveSocket((id) => ({ id, type: 'complete' })) {
  send(raw: string) {
    if ((JSON.parse(raw) as Message).type === 'connection_init') this.close(4401, 'authentication is required')
  }
}

export function refusingLiveSocket(code: string, message: string) {
  return liveSocket((id) => ({ id, type: 'error', payload: [{ message, extensions: { code } }] }))
}
