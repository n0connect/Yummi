import { defineConfig } from 'vitest/config'

export default defineConfig({
  test: {
    globals: true,
    environment: 'jsdom',
    // Use RFC 2606 .invalid so jsdom's window.location.host never collides with
    // a live Yummi stack running on localhost:3000 during unit tests.
    environmentOptions: {
      jsdom: {
        url: 'http://yummi.invalid/',
      },
    },
    setupFiles: './src/test/setup.ts',
    // CSS imports (including xterm.css) are skipped in tests — they have no
    // functional value in jsdom and would otherwise cause resolution errors.
    css: false,
  },
})
