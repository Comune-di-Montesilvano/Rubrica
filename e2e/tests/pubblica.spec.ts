import { expect, test } from '@playwright/test';
import { cerca } from './helpers';

// Rubrica pubblica: contatti sincronizzati dal finto AD, senza login.
test.describe('rubrica pubblica', () => {
  test('ricerca per cognome mostra nome e interno', async ({ page }) => {
    await page.goto('/');
    const risultati = await cerca(page, 'rossi');
    await expect(risultati).toContainText('Mario Rossi');
    await expect(risultati).toContainText('501');
  });

  test('nomi con apostrofo', async ({ page }) => {
    await page.goto('/');
    await expect(await cerca(page, 'alessandro')).toContainText("Anna D'Alessandro");
  });

  test('account disattivato in AD non compare', async ({ page }) => {
    await page.goto('/');
    const risultati = await cerca(page, 'verdi');
    await expect(risultati).not.toContainText('Luca Verdi');
    // Il collega attivo dello stesso ufficio invece si'.
    await expect(await cerca(page, 'ragioneria')).toContainText('Giulia Bianchi');
  });

  test('scheda contatto ed export vCard', async ({ page, request }) => {
    await page.goto('/contacts/giulia.bianchi');
    await expect(page.getByText('Giulia Bianchi').first()).toBeVisible();
    await expect(page.getByText('giulia.bianchi@comune.test').first()).toBeVisible();
    const vcf = await request.get('/contacts/giulia.bianchi/export');
    expect(vcf.ok()).toBeTruthy();
    const body = await vcf.text();
    expect(body).toContain('BEGIN:VCARD');
    expect(body).toContain('FN:Giulia Bianchi');
  });

  // Contratto usato dalla ricerca a tendina di CruscottoPA e dalla rubrica remota:
  // i nomi dei campi non devono cambiare.
  test('API /api/cerca', async ({ request }) => {
    const res = await request.get('/api/cerca?q=bianchi');
    expect(res.ok()).toBeTruthy();
    expect(await res.json()).toEqual([
      { uid: 'giulia.bianchi', nome: 'Giulia Bianchi', reparto: 'Ragioneria', interno: '502', mail: 'giulia.bianchi@comune.test' },
    ]);
    expect(await (await request.get('/api/cerca?q=v')).json()).toEqual([]);
    expect(await (await request.get('/api/cerca?q=verdi')).json()).toEqual([]);
  });
});
