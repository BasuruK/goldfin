import { defineConfig } from '@playwright/test';

export default defineConfig({
  testDir: './tests',
  testMatch: ['**/*.spec.ts'],
  use: { baseURL: 'http://127.0.0.1:5175' },
  webServer: {
    cwd: process.env.GOLDFIN_PREVIEW_DIR ?? '.',
    command: 'pnpm run build && pnpm run preview:test',
    url: 'http://127.0.0.1:5175',
    timeout: 120_000
  }
});
