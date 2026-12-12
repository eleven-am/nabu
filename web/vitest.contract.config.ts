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
    setupFiles: ['src/lib/data/sweep.setup.ts'],
    include: ['src/**/*.contract.ts'],
    testTimeout: 60_000,
    fileParallelism: false,
  },
})
