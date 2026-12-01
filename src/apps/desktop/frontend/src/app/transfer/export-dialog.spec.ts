import { TestBed } from '@angular/core/testing';

import { click, find, render, settle, text, type } from '../../testing/render';
import { demoBackend, fixtures } from '../../testing/workspace';
import { AppSettings } from '../core/settings.store';
import { WorkspaceStore } from '../core/workspace.store';
import { ExportDialog } from './export-dialog';
import { ExportStart, Transfer } from './transfer';

async function renderDialog(start: ExportStart, lang: 'en' | 'fr' = 'en') {
  const fixture = await render(ExportDialog, {
    lang,
    providers: [
      {
        provide: Transfer,
        useFactory: () => {
          const t = new Transfer();
          t.exporting.set(start);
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

type Fixture = Awaited<ReturnType<typeof renderDialog>>;
const checkbox = (fixture: Fixture, label: string) =>
  [...(fixture.nativeElement as HTMLElement).querySelectorAll('label.check')]
    .find((l) => l.textContent?.includes(label))!
    .querySelector('input') as HTMLInputElement;
const path = (fixture: Fixture) => find(fixture, '#export-path') as HTMLInputElement;

describe('Export dialog', () => {
  it('exports a folder as OpenAPI with its options where Go suggests, and lists what was lost', async () => {
    const backend = demoBackend()
      .on('ExportService.SuggestExportPath', (r: { format: string; yaml: boolean }) =>
        r.format === 'openapi'
          ? `/home/me/customers.openapi.${r.yaml ? 'yaml' : 'json'}`
          : '/home/me/customers.otter.json',
      )
      .on('ExportService.Export', {
        path: '/home/me/customers.openapi.json',
        warnings: [{ code: 'SCRIPT_NOT_CONVERTED', params: { kind: 'post' }, count: 2 }],
      });
    const fixture = await renderDialog({ workspaceId: 1, folderId: 1, name: 'customers' });
    expect(text(fixture)).toContain('Export “customers”');
    // Content: the folder it was opened on, or the whole workspace.
    expect(text(fixture)).toContain('Workspace Payments API 4 requests');
    expect(text(fixture)).toContain('Folder customers 3 requests, 1 subfolder');
    expect(
      find(fixture, 'input[name="export-content"]:checked').closest('label')!.textContent,
    ).toContain('Folder');
    expect(text(fixture)).toContain('read back by Otter without loss');
    expect(path(fixture).value).toBe('/home/me/customers.otter.json');

    await click(fixture, 'OpenAPI 3.1', '.format-card');
    expect(text(fixture)).toContain('Folders become tags');
    await click(fixture, 'JSON', '.seg button');
    expect(path(fixture).value).toBe('/home/me/customers.openapi.json');
    checkbox(fixture, 'Request bodies as examples').click();
    expect(text(fixture)).not.toContain('written in clear');
    checkbox(fixture, 'Include secret values').click();
    await settle(fixture);
    expect(text(fixture)).toContain('Secret values will be written in clear in the file');

    await click(fixture, 'Export', '.dialog-foot button.primary');
    expect(backend.argsOf('ExportService.Export')).toEqual([
      [
        {
          workspaceId: 1,
          folderId: 1,
          format: 'openapi',
          includeSecrets: true,
          yaml: false,
          examples: false,
          servers: true,
          path: '/home/me/customers.openapi.json',
        },
      ],
    ]);
    expect(find(fixture, '.path').textContent).toBe('/home/me/customers.openapi.json');
    expect(text(fixture)).toContain('Post-request scripts are not converted. ×2');
    await click(fixture, 'Close', '.dialog-foot button');
    expect(TestBed.inject(Transfer).exporting()).toBeNull();
  });

  it('exports the whole workspace as a Bruno folder, in the folder browsed to', async () => {
    const backend = demoBackend()
      .on('ExportService.SuggestExportPath', '/home/me')
      .on('ExportService.ChooseExportPath', '/home/me/collections')
      .on('ExportService.Export', {
        path: '/home/me/collections/Payments API',
        warnings: [{ code: 'VARIABLES_LOST', params: { level: 'request' }, count: 1 }],
      });
    const fixture = await renderDialog({ workspaceId: 1, folderId: 0, name: 'Payments API' });
    expect(text(fixture)).not.toContain('Content'); // nothing to choose
    await click(fixture, 'Bruno', '.format-card');
    expect(text(fixture)).toContain('A YAML collection folder (Bruno 3 and later)');
    expect(text(fixture)).toContain('Destination folder');
    await click(fixture, 'Browse');
    expect(path(fixture).value).toBe('/home/me/collections');
    await click(fixture, 'Export', '.dialog-foot button.primary');
    expect(backend.argsOf('ExportService.Export')[0][0]).toMatchObject({
      format: 'bruno',
      folderId: 0,
      path: '/home/me/collections',
    });
    expect(text(fixture)).toContain('Request variables have no equivalent in this format.');
  });

  it('keeps a typed path, and needs one', async () => {
    const backend = demoBackend().on(
      'ExportService.SuggestExportPath',
      '/home/me/Payments API.otter.json',
    );
    const fixture = await renderDialog({ workspaceId: 1, folderId: 0, name: 'Payments API' }, 'fr');
    await type(fixture, path(fixture), '');
    expect(find(fixture, '.dialog-foot button.primary')).toHaveProperty('disabled', true);
    await type(fixture, path(fixture), '/tmp/a.json');
    checkbox(fixture, 'Inclure les valeurs secrètes').click();
    await settle(fixture);
    expect(path(fixture).value).toBe('/tmp/a.json');
    await click(fixture, 'Exporter', '.dialog-foot button.primary');
    expect(backend.argsOf('ExportService.Export')[0][0]).toMatchObject({
      path: '/tmp/a.json',
      format: 'otter',
    });
  });
});
