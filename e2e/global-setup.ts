import { request } from '@playwright/test';
import { RUBRICA_URL } from './playwright.config';

// Il primo sync dal finto AD parte all'avvio di Rubrica: si attende che i contatti ci siano
// (stessa API della ricerca a tendina) prima di eseguire i test.
export default async function globalSetup() {
  const api = await request.newContext({ baseURL: RUBRICA_URL });
  const deadline = Date.now() + 90_000;
  let last = '';
  while (Date.now() < deadline) {
    try {
      const res = await api.get('/api/cerca?q=rossi');
      last = `${res.status()} ${await res.text()}`;
      if (res.ok() && (await res.json()).length > 0) {
        await api.dispose();
        return;
      }
    } catch (e) {
      last = String(e);
    }
    await new Promise((r) => setTimeout(r, 2_000));
  }
  await api.dispose();
  throw new Error(`Sync dal finto AD non completato in 90s (ultima risposta: ${last})`);
}
