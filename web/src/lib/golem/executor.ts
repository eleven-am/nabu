import type { QueryClient } from '@tanstack/react-query'
import { GolemClient, type Credentials, type SocketFactory } from '@eleven-am/golem-client'
import { golemClientManifest } from '@contract/zz_golem_client.gen'
import { viewerZone } from '@/lib/dates/viewerZone'

export interface ExecutorTransport {
  readonly fetch?: typeof globalThis.fetch
  readonly createSocket?: SocketFactory
}

function viewerZoneCredentials(): Credentials {
  const timezone = viewerZone()
  return { headers: { 'X-Nabu-Timezone': timezone }, connectionParams: { timezone } }
}

export function createExecutor(queryClient: QueryClient, url: string, transport: ExecutorTransport = {}) {
  return new GolemClient({ queryClient, url, manifest: golemClientManifest, credentials: viewerZoneCredentials, ...transport })
}
