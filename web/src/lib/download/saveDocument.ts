import { DataError, failureFromResponse } from '@/lib/golem/failures'
import { reportUnauthorized } from '@/lib/golem/unauthorized'

const ATTACHMENT_NAME = /filename="((?:[^"\\]|\\.)*)"/
const REVOKE_AFTER_MS = 1_000

async function fetchDocument(href: string) {
  try {
    return await fetch(href, { credentials: 'same-origin' })
  } catch {
    throw new DataError({ kind: 'network' })
  }
}

function unquoted(quoted: string) {
  try {
    return JSON.parse(`"${quoted}"`) as string
  } catch {
    return quoted.replace(/\\(.)/g, '$1')
  }
}

function fileNameOf(response: Response, href: string) {
  const quoted = ATTACHMENT_NAME.exec(response.headers.get('Content-Disposition') ?? '')?.[1]
  if (quoted) return unquoted(quoted)
  return new URL(href, location.origin).pathname.split('/').pop() || 'document.pdf'
}

function saveBlob(blob: Blob, fileName: string) {
  const url = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = fileName
  anchor.click()
  setTimeout(() => URL.revokeObjectURL(url), REVOKE_AFTER_MS)
}

export async function saveDocument(href: string) {
  const response = await fetchDocument(href)
  if (!response.ok) {
    const failure = failureFromResponse(response.status, null)
    if (failure.kind === 'unauthorized') reportUnauthorized()
    throw new DataError(failure)
  }
  saveBlob(await response.blob(), fileNameOf(response, href))
}
