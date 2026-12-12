import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import { tanstackRouter } from '@tanstack/router-plugin/vite'
import type { IncomingMessage } from 'node:http'
import type { ProxyOptions } from 'vite'

const backend = new URL(process.env.NABU_DEV_BACKEND ?? 'http://localhost:18080').origin

function isOwnDevelopmentOrigin(origin: string, host: string) {
  try {
    const source = new URL(origin)
    return (source.protocol === 'http:' || source.protocol === 'https:') && source.host === host
  } catch {
    return false
  }
}

function rejectForeignDevelopmentSocket(request: IncomingMessage) {
  if (request.headers.upgrade?.toLowerCase() !== 'websocket') return undefined
  const origin = request.headers.origin
  const host = request.headers.host
  return origin && host && isOwnDevelopmentOrigin(origin, host) ? undefined : false
}

function proxyToBackend(ws = false): ProxyOptions {
  return {
    target: backend,
    changeOrigin: !ws,
    ws,
    bypass: ws ? rejectForeignDevelopmentSocket : undefined,
  }
}

export default defineConfig({
  plugins: [
    tanstackRouter({ target: 'react', autoCodeSplitting: true }),
    react(),
    tailwindcss(),
  ],
  resolve: {
    alias: {
      '@': new URL('./src', import.meta.url).pathname,
      '@contract': new URL('../internal/store', import.meta.url).pathname,
    },
  },
  server: {
    port: 5173,
    strictPort: true,
    fs: { allow: ['..'] },
    proxy: {
      '/graphql': proxyToBackend(true),
      '/v1': proxyToBackend(),
      '/oauth': proxyToBackend(),
      '/.well-known': proxyToBackend(),
      '/mcp': proxyToBackend(),
    },
  },
  test: {
    environment: 'jsdom',
    pool: 'forks',
    env: { LC_ALL: 'en_GB.UTF-8', LANG: 'en_GB.UTF-8', TZ: 'UTC' },
    include: ['src/**/*.test.ts', 'src/**/*.test.tsx'],
  },
})
