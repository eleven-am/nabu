export const TEST_INCARNATION = '0123456789abcdef0123456789abcdef'

type Fetch = (input: never, init?: RequestInit) => Promise<Response>
type GolemBlock = Record<string, unknown>

function golemBlockOf(init: RequestInit | undefined): GolemBlock | null {
  if (typeof init?.body !== 'string') return null
  try {
    const found = (JSON.parse(init.body) as { extensions?: { golem?: GolemBlock } }).extensions?.golem
    return found ?? null
  } catch {
    return null
  }
}

export function discoveryReply(init: RequestInit | undefined): Response | null {
  const block = golemBlockOf(init)
  if (block === null || block['discover'] === undefined) return null
  return new Response(JSON.stringify({ data: null, extensions: { golem: { ...block, dataIncarnation: TEST_INCARNATION } } }), { status: 200 })
}

export function stampedBody<B extends object>(body: B): B & { extensions: { golem: { dataIncarnation: string } } } {
  const extensions = (body as { extensions?: object }).extensions
  return { ...body, extensions: { ...extensions, golem: { dataIncarnation: TEST_INCARNATION } } }
}

async function stamped(response: Response): Promise<Response> {
  const text = await response.text()
  if (text === '') return new Response(null, response)
  try {
    const parsed: unknown = JSON.parse(text)
    if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) return new Response(text, response)
    return new Response(JSON.stringify(stampedBody(parsed)), response)
  } catch {
    return new Response(text, response)
  }
}

export function withIncarnation<F extends Fetch>(inner: F): F {
  return (async (input, init) => discoveryReply(init) ?? stamped(await inner(input, init))) as F
}
