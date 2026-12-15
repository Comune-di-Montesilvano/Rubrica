import AxeBuilder from '@axe-core/playwright';
import { expect, test, type Page } from '@playwright/test';
import { REMOTA_URL } from '../playwright.config';

// Rubrica remota (centralinista ipovedente): password unica, ricerca attraverso Rubrica,
// pagine senza violazioni WCAG 2.1 AA rilevabili automaticamente.
test.use({ baseURL: REMOTA_URL });

async function nessunaViolazione(page: Page) {
  const r = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze();
  expect(r.violations.map((v) => `${v.id}: ${v.help} (${v.nodes.length})`)).toEqual([]);
}

async function entra(page: Page, password: string) {
  await page.goto('/login');
  await page.getByLabel('Password').fill(password);
  await page.getByRole('button', { name: 'Entra' }).click();
}

test('password sbagliata: avviso accessibile, mai un 4xx', async ({ page }) => {
  await page.goto('/login');
  await nessunaViolazione(page);
  const risposta = page.waitForResponse((r) => r.request().method() === 'POST');
  await entra(page, 'sbagliata');
  expect((await risposta).status()).toBeLessThan(400);
  await expect(page.getByRole('alert')).toBeVisible();
  await expect(page.getByLabel('Password')).toHaveAttribute('aria-invalid', 'true');
});

test('ricerca di una persona', async ({ page }) => {
  await entra(page, process.env.REMOTA_PASSWORD ?? '');
  const campo = page.getByLabel('Cerca una persona o un ufficio');
  await expect(campo).toBeVisible();
  await campo.fill('rossi');
  await page.getByRole('button', { name: 'Cerca' }).click();
  await expect(page.getByRole('heading', { level: 4 }).filter({ hasText: 'Mario Rossi' })).toBeVisible();
  await expect(page.getByText('Ricerca non disponibile')).toHaveCount(0);
  await nessunaViolazione(page);
});
