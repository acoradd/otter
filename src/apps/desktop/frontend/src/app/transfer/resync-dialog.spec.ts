import { TestBed } from '@angular/core/testing';

import { backendFailure } from '../../testing/backend';
import { buttons, click, find, render, settle, text } from '../../testing/render';
import { demoBackend, fixtures } from '../../testing/workspace';
import { ResyncDialog } from './resync-dialog';
import { Transfer } from './transfer';

async function renderDialog(lang: 'en' | 'fr' = 'en') {
  const fixture = await render(ResyncDialog, {
    lang,
    providers: [
      {
        provide: Transfer,
        useFactory: () => {
          const t = new Transfer();
          t.resyncing.set({ folderId: 30, name: 'Petstore' });
          return t;
        },
      },
    ],
  });
  await settle(fixture);
  return fixture;
}

describe('Resync dialog', () => {
  it('shows what changed in the document, then applies it', async () => {
    const backend = demoBackend().on('ImportService.AnalyzeResync', fixtures.resyncAnalysis());
    const fixture = await renderDialog();
    expect(backend.argsOf('ImportService.AnalyzeResync')).toEqual([[30]]);
    const shown = text(fixture);
    for (const want of [
      'Resynchronize “Petstore”',
      'https://pets.test/openapi.yaml',
      '1 request to add',
      'Order · store',
      '2 requests to update',
      'List pets',
      '1 request gone from the document: delete it yourself if you want',
      '1 request unchanged',
    ]) {
      expect(shown).toContain(want);
    }
    await click(fixture, 'Apply');
    expect(backend.argsOf('ImportService.ApplyResync')).toEqual([['resync-token']]);
    expect(TestBed.inject(Transfer).resyncing()).toBeNull();
  });

  it('says when the document did not change, with nothing to apply', async () => {
    demoBackend().on('ImportService.AnalyzeResync', {
      ...fixtures.resyncAnalysis(),
      same: true,
      added: [],
      updated: [],
      removed: [],
      conflicts: [{ requestId: 7, name: 'Get pet', key: 'GET /pets/{id}' }],
      unchanged: 3,
    });
    const fixture = await renderDialog('fr');
    expect(text(fixture)).toContain(
      'Le document n’a pas changé depuis la dernière synchronisation.',
    );
    expect(text(fixture)).toContain('1 requête modifiée dans le document mais aussi ici');
    expect(buttons(fixture, '.dialog-actions button').map((b) => b.textContent?.trim())).toEqual([
      'Fermer',
    ]);
  });

  it('shows why the document could not be read', async () => {
    demoBackend().on('ImportService.AnalyzeResync', () => {
      throw backendFailure('FETCH_STATUS', { status: '404' });
    });
    const fixture = await renderDialog();
    expect(find(fixture, '[role="alert"]').textContent).toContain('The server answered 404.');
  });
});
