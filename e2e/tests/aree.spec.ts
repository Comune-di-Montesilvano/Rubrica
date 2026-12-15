import { expect, test } from '@playwright/test';
import { loginAdmin } from './helpers';

// Area con regola "Gruppo AD": il sync risolve i membri annidati con
// LDAP_MATCHING_RULE_IN_CHAIN (Anna e' in GG_Tecnici tramite GG_ProtezioneCivile).
test('area da gruppo AD con membri annidati', async ({ page }) => {
  const area = `Tecnici E2E ${Date.now().toString(36)}`;
  await loginAdmin(page);
  await page.goto('/admin/areas');
  await page.getByPlaceholder('Nuova area (es. Fornitori esterni)').fill(area);
  await page.getByRole('button', { name: 'Aggiungi area' }).click();

  const riga = page.locator('tr').filter({ has: page.locator(`input[value="${area}"]`) });
  await riga.getByRole('link', { name: 'nessuna regola' }).click();
  await expect(page).toHaveURL(/\/admin\/areas\/\d+$/);

  const form = page.locator('form.rule-form').first();
  await form.locator('select[name="kind"]').selectOption('adgroup');
  await form.locator('input[name="value"]').fill('CN=GG_Tecnici,OU=Gruppi,DC=comune,DC=test');
  await form.getByRole('button', { name: 'Aggiungi regola' }).click();
  await expect(page.getByRole('listitem').filter({ hasText: 'Gruppo AD gg_tecnici' })).toBeVisible();

  // La modifica delle regole avvia il sync: membri ricalcolati a sync concluso.
  const dettaglio = page.url();
  await expect(async () => {
    await page.goto(dettaglio);
    await expect(page.getByRole('heading', { name: 'Membri attuali (2)' })).toBeVisible({ timeout: 2_000 });
  }).toPass({ timeout: 45_000 });
  await expect(page.getByText("Anna D'Alessandro")).toBeVisible();

  // Rubrica pubblica: l'area nel menu con i suoi due membri.
  await page.goto('/');
  await page.locator('.rail-item', { hasText: area }).first().click();
  const risultati = page.locator('#search-results');
  await expect(risultati).toContainText('Mario Rossi');
  await expect(risultati).toContainText("Anna D'Alessandro");
  await expect(risultati).not.toContainText('Giulia Bianchi');
});
