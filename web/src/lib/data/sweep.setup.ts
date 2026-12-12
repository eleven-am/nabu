Object.defineProperty(globalThis, 'location', { value: new URL(process.env['NABU_CONTRACT_ORIGIN'] ?? 'http://localhost'), configurable: true })
