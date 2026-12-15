import { expect, type Page } from '@playwright/test';

// Utenti del finto AD (e2e/fakead/directory.json): password di sola prova.
export const ADMIN = { user: 'mario.rossi', password: 'e2e-mario-non-segreta' };
export const NON_ADMIN = { user: 'giulia.bianchi', password: 'e2e-giulia-non-segreta' };

export async function login(page: Page, who: { user: string; password: string }) {
  await page.goto('/login');
  await page.getByLabel('Nome utente').fill(who.user);
  await page.getByLabel('Password').fill(who.password);
  await page.getByRole('button', { name: 'Accedi' }).click();
}

export async function loginAdmin(page: Page) {
  await login(page, ADMIN);
  await expect(page).toHaveURL(/\/admin$/);
}

// Ricerca della rubrica pubblica (HTMX, risultati in #search-results). Il campo cerca su
// `keyup changed`: si digita come un utente (fill() non genera keyup).
export async function cerca(page: Page, q: string) {
  const campo = page.locator('#search-q');
  await campo.clear();
  const risposta = page.waitForResponse((r) => r.url().includes('/search?') && r.url().includes(`q=${encodeURIComponent(q)}`));
  await campo.pressSequentially(q);
  await risposta;
  return page.locator('#search-results');
}
