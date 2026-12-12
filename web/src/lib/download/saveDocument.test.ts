import { afterEach, describe, expect, it, vi } from 'vitest'
import { failureOf } from '@/lib/golem/failures'
import { onUnauthorized } from '@/lib/golem/unauthorized'
import { saveDocument } from './saveDocument'

const statement = '/v1/statements/all.pdf?timezone=Europe%2FParis'

function stubDocument(response: Response) {
  vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(response)))
  Object.assign(URL, { createObjectURL: vi.fn(() => 'blob:statement'), revokeObjectURL: vi.fn() })
  return vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => undefined)
}

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe('saving a document', () => {
  it('saves the downloaded file under the name the server gives it', async () => {
    const click = stubDocument(new Response(new Blob(['%PDF']), { status: 200, headers: { 'Content-Disposition': 'attachment; filename="statement-2026-11.pdf"' } }))

    await saveDocument(statement)

    expect(click).toHaveBeenCalledTimes(1)
    expect((click.mock.contexts[0] as HTMLAnchorElement).download).toBe('statement-2026-11.pdf')
  })

  it('keeps a server name that needed quoting', async () => {
    const click = stubDocument(new Response(new Blob(['%PDF']), { status: 200, headers: { 'Content-Disposition': String.raw`attachment; filename="Leo \"Paris\" \\ trip.pdf"` } }))

    await saveDocument(statement)

    expect((click.mock.contexts[0] as HTMLAnchorElement).download).toBe(String.raw`Leo "Paris" \ trip.pdf`)
  })

  it('ends the session instead of saving an error page when the session has ended', async () => {
    const click = stubDocument(new Response('unauthenticated', { status: 401 }))
    const ended = vi.fn()
    const stop = onUnauthorized(ended)

    const failure = await saveDocument(statement).catch((error: unknown) => failureOf(error))

    stop()
    expect(failure).toEqual({ kind: 'unauthorized' })
    expect(ended).toHaveBeenCalledTimes(1)
    expect(click).not.toHaveBeenCalled()
  })
})
