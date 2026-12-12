import { defineConfig } from 'vitest/config'

export default defineConfig({
  resolve: {
    alias: {
      '@': new URL('./src', import.meta.url).pathname,
      '@contract': new URL('../internal/store', import.meta.url).pathname,
    },
  },
  test: {
    environment: 'node',
    include: ['src/**/*.documents.ts'],
  },
})
