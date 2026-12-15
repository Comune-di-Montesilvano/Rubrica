import { expect, test } from '@playwright/test';
import { ADMIN, NON_ADMIN, login, loginAdmin } from './helpers';

// Login contro il finto AD (bind con userPrincipalName) e abilitazione admin (ADMIN_USERS).
test.describe('accesso amministrazione', () => {
  test('password sbagliata: messaggio di errore', async ({ page }) => {
    await login(page, { user: ADMIN.user, password: 'sbagliata' });
    await expect(page).toHaveURL(/\/login\?error=1$/);
    await expect(page.getByRole('alert')).toHaveText('Nome utente o password non corretti.');
  });

  test('utente AD non admin: accesso negato con spiegazione', async ({ page }) => {
    await login(page, NON_ADMIN);
    await expect(page).toHaveURL(/\/login\?error=2$/);
    await expect(page.getByRole('alert')).toContainText('non è abilitato');
  });

  test('admin entra e esce', async ({ page }) => {
    await loginAdmin(page);
    // Gia' autenticato: /login rimanda all'admin invece di mostrare di nuovo il form.
    await page.goto('/login');
    await expect(page).toHaveURL(/\/admin$/);
  });

  test('admin senza sessione rimanda al login', async ({ page }) => {
    await page.goto('/admin/areas');
    await expect(page).toHaveURL(/\/login$/);
  });
});

// CardDAV: Basic auth con le credenziali AD di qualunque utente attivo.
test.describe('CardDAV', () => {
  const auth = (u: string, p: string) => ({ Authorization: 'Basic ' + Buffer.from(`${u}:${p}`).toString('base64') });

  test('senza credenziali o con password errata: 401', async ({ request }) => {
    expect((await request.get('/carddav/mario.rossi.vcf')).status()).toBe(401);
    expect((await request.get('/carddav/mario.rossi.vcf', { headers: auth(NON_ADMIN.user, 'sbagliata') })).status()).toBe(401);
  });

  test('vCard di un contatto e PROPFIND della rubrica', async ({ request }) => {
    const headers = auth(NON_ADMIN.user, NON_ADMIN.password);
    const vcf = await request.get('/carddav/mario.rossi.vcf', { headers });
    expect(vcf.status()).toBe(200);
    expect(await vcf.text()).toContain('FN:Mario Rossi');

    const pf = await request.fetch('/carddav/', { method: 'PROPFIND', headers: { ...headers, Depth: '1' } });
    expect(pf.status()).toBe(207);
    const xml = await pf.text();
    expect(xml).toContain('mario.rossi.vcf');
    expect(xml).not.toContain('luca.verdi');
  });
});
