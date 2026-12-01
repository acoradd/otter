import { TestBed } from '@angular/core/testing';

import { backendFailure } from '../../testing/backend';
import { buttons, choose, click, find, render, settle, text, type } from '../../testing/render';
import { demoBackend, fixtures } from '../../testing/workspace';
import { AppSettings } from '../core/settings.store';
import { WorkspaceStore } from '../core/workspace.store';
import { ImportDialog } from './import-dialog';
import { ImportStart, Transfer } from './transfer';

async function renderDialog(start: ImportStart, lang: 'en' | 'fr' = 'en') {
  const fixture = await render(ImportDialog, {
    lang,
    providers: [
      {
        provide: Transfer,
        useFactory: () => {
          const t = new Transfer();
          t.importing.set(start);
          return t;
        },
      },
    ],
  });
  await TestBed.inject(AppSettings).load();
  await TestBed.inject(WorkspaceStore).refresh();
  await settle(fixture);
  return fixture;
}

/** The text of the chosen destination. */
const checkedTarget = (fixture: Awaited<ReturnType<typeof renderDialog>>) =>
  (
    find(fixture, 'input[name="import-target"]:checked').closest('label')?.textContent ?? ''
  ).replace(/\s+/g, ' ');

describe('Import dialog', () => {
  it('analyses dropped files, then imports them into a new workspace', async () => {
    const backend = demoBackend()
      .on('ImportService.AnalyzeImport', fixtures.importAnalysis())
      .on('ImportService.RunImport', { workspaceId: 7, folderId: 12, secretsDropped: 0 });
    const fixture = await renderDialog({
      workspaceId: 0,
      parentId: 0,
      paths: ['/in/shop.postman_collection.json', '/in/dev.postman_environment.json'],
    });

    expect(backend.argsOf('ImportService.AnalyzeImport')).toEqual([
      [
        {
          paths: ['/in/shop.postman_collection.json', '/in/dev.postman_environment.json'],
          url: '',
          text: '',
          workspaceId: 0, // analysed at once, before the workspaces load here
        },
      ],
    ]);
    const shown = text(fixture);
    for (const want of [
      'shop.postman_collection.json',
      'Shop API',
      'Postman',
      'Environments: Dev',
      '1 secret value will be left empty: the keyring of your system is not available.',
      'Pre-request scripts are not converted.',
      'Test scripts are not converted.',
      '“oauth2” authentication is not supported',
      'GraphQL bodies become JSON bodies',
    ]) {
      expect(shown).toContain(want);
    }
    expect(
      buttons(fixture, '.tile').map((t) =>
        [...t.children].map((c) => c.textContent?.trim()).join(' '),
      ),
    ).toEqual(['7 requests', '2 folders', '1 environment', '1 secret']);
    // The source follows what Go recognized.
    expect(find(fixture, '.source-card.active').textContent).toContain('Postman');
    expect(checkedTarget(fixture)).toContain('New workspace');
    expect((find(fixture, '#import-name') as HTMLInputElement).value).toBe('Shop API');

    await click(fixture, 'Import 7 requests', '.dialog-foot button');
    expect(backend.argsOf('ImportService.RunImport')).toEqual([
      ['import-token', { workspaceId: 0, parentId: 0, name: 'Shop API', keepUrl: false }],
    ]);
    expect(backend.argsOf('WorkspaceService.OpenWorkspace')).toEqual([[7]]);
    expect(TestBed.inject(Transfer).importing()).toBeNull();
  });

  it('imports a URL into a folder of the open workspace, keeping the URL', async () => {
    const backend = demoBackend()
      .on('ImportService.AnalyzeImport', {
        ...fixtures.importAnalysis(),
        format: 'openapi',
        name: 'Petstore',
        environments: ['pets.test'],
        secrets: 0,
        noKeyring: false,
        warnings: [],
        resyncable: true,
      })
      .on('ImportService.RunImport', { workspaceId: 1, folderId: 30, secretsDropped: 0 });
    const fixture = await renderDialog({ workspaceId: 1, parentId: 4, paths: [] }, 'fr');

    expect(find(fixture, '.source-card.active').textContent).toContain('OpenAPI');
    expect(buttons(fixture).find((b) => b.textContent?.includes('Analyser'))).toHaveProperty(
      'disabled',
      true,
    );
    await type(
      fixture,
      find(fixture, '#import-url') as HTMLInputElement,
      'https://pets.test/openapi.yaml',
    );
    await click(fixture, 'Analyser');
    expect(backend.argsOf('ImportService.AnalyzeImport')[0]).toEqual([
      { paths: [], url: 'https://pets.test/openapi.yaml', text: '', workspaceId: 1 },
    ]);
    expect(text(fixture)).toContain('Document OpenAPI');
    expect(checkedTarget(fixture)).toContain('Workspace');
    expect(checkedTarget(fixture)).not.toContain('Nouveau');
    expect((find(fixture, '#import-folder') as HTMLSelectElement).value).toBe('4');
    const keep = find(fixture, 'input[type="checkbox"]') as HTMLInputElement;
    expect(keep.checked).toBe(true);
    expect(text(fixture)).toContain('Garder l’URL pour resynchroniser plus tard');

    await choose(fixture, find(fixture, '#import-folder') as HTMLSelectElement, '0');
    await click(fixture, 'Importer 7 requêtes', '.dialog-foot button');
    expect(backend.argsOf('ImportService.RunImport')).toEqual([
      ['import-token', { workspaceId: 1, parentId: 0, name: 'Petstore', keepUrl: true }],
    ]);
    expect(backend.argsOf('WorkspaceService.OpenWorkspace')).toEqual([]);
  });

  it('shows the code Go refuses with, and the secrets left empty', async () => {
    const backend = demoBackend()
      .on('ImportService.AnalyzeImport', () => {
        throw backendFailure('IMPORT_UNKNOWN_FORMAT');
      })
      .on('ImportService.RunImport', { workspaceId: 1, folderId: 30, secretsDropped: 2 });
    const fixture = await renderDialog({ workspaceId: 1, parentId: 0, paths: [] });

    await click(fixture, 'cURL command', '.source-card');
    await type(fixture, find(fixture, '#import-text') as HTMLTextAreaElement, 'hello');
    await click(fixture, 'Analyze');
    expect(find(fixture, '[role="alert"]').textContent).toContain(
      'Otter does not recognize this format.',
    );
    expect(buttons(fixture, '.dialog-foot button')[1]).toHaveProperty('disabled', true);

    backend.on('ImportService.AnalyzeImport', fixtures.importAnalysis());
    await type(fixture, find(fixture, '#import-text') as HTMLTextAreaElement, '{"info":{}}');
    await click(fixture, 'Analyze');
    expect(text(fixture)).not.toContain('does not recognize');
    await click(fixture, 'Import', '.dialog-foot button');
    expect(text(fixture)).toContain(
      'Imported. 2 secret values were left empty: enter them again in the environments.',
    );
    await click(fixture, 'Close');
    expect(TestBed.inject(Transfer).importing()).toBeNull();
  });
});
