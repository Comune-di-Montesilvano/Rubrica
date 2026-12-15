import { defineConfig, devices } from '@playwright/test';

// URL dei servizi sulla rete interna dello stack (e2e/run.sh).
export const RUBRICA_URL = process.env.RUBRICA_URL ?? 'http://localhost:18080';
export const REMOTA_URL = process.env.REMOTA_URL ?? 'http://localhost:18090';

export default defineConfig({
  testDir: './tests',
  globalSetup: './global-setup.ts',
  // Stack condiviso e un solo DB: un worker, ordine dei log leggibile.
  workers: 1,
  fullyParallel: false,
  // Un retry solo in CI (guasto transitorio): Playwright lo segnala comunque come "flaky".
  retries: process.env.CI ? 1 : 0,
  forbidOnly: !!process.env.CI,
  timeout: 60_000,
  expect: { timeout: 15_000 },
  reporter: [['list'], ['html', { open: 'never', outputFolder: 'playwright-report' }]],
  outputDir: 'test-results',
  use: {
    baseURL: RUBRICA_URL,
    // Trace e screenshot solo dei test falliti.
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
    video: 'off',
    locale: 'it-IT',
    timezoneId: 'Europe/Rome',
  },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
});
