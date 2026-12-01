import { TestBed } from '@angular/core/testing';

import { click, find, render, settle, text } from '../../testing/render';
import { demoBackend } from '../../testing/workspace';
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
  await settle(fixture);
  return fixture;
}

const checkbox = (fixture: Awaited<ReturnType<typeof renderDialog>>, label: string) =>
  [...(fixture.nativeElement as HTMLElement).querySelectorAll('label.check')]
    .find((l) => l.textContent?.includes(label))!
    .querySelector('input') as HTMLInputElement;

describe('Export dialog', () => {
  it('exports a folder as OpenAPI with its options, and lists what was lost', async () => {
    const backend = demoBackend().on('ExportService.Export', {
      path: '/home/me/cards.openapi.json',
      warnings: [{ code: 'SCRIPT_NOT_CONVERTED', params: { kind: 'post' }, count: 2 }],
    });
    const fixture = await renderDialog({ workspaceId: 1, folderId: 4, name: 'cards' });
    expect(text(fixture)).toContain('Export “cards”');
    expect(text(fixture)).toContain('read back by Otter without loss');

    await click(fixture, 'OpenAPI 3.1');
    expect(text(fixture)).toContain('Folders become tags');
    await click(fixture, 'JSON');
    checkbox(fixture, 'Request bodies as examples').click();
    expect(text(fixture)).not.toContain('written in clear');
    checkbox(fixture, 'Include secret values').click();
    await settle(fixture);
    expect(text(fixture)).toContain('Secret values will be written in clear in the file');

    await click(fixture, 'Export…');
    expect(backend.argsOf('ExportService.Export')).toEqual([
      [
        {
          workspaceId: 1,
          folderId: 4,
          format: 'openapi',
          includeSecrets: true,
          yaml: false,
          examples: false,
          servers: true,
        },
      ],
    ]);
    expect(find(fixture, '.path').textContent).toBe('/home/me/cards.openapi.json');
    expect(text(fixture)).toContain('Post-request scripts are not converted. ×2');
    await click(fixture, 'Close');
    expect(TestBed.inject(Transfer).exporting()).toBeNull();
  });

  it('exports a Bruno collection folder', async () => {
    const backend = demoBackend().on('ExportService.Export', {
      path: '/home/me/Payments API',
      warnings: [{ code: 'VARIABLES_LOST', params: { level: 'request' }, count: 1 }],
    });
    const fixture = await renderDialog({ workspaceId: 1, folderId: 0, name: 'Payments API' });
    await click(fixture, 'Bruno');
    expect(text(fixture)).toContain('A YAML collection folder (Bruno 3 and later)');
    expect(text(fixture)).not.toContain('YAML JSON');
    await click(fixture, 'Export…');
    expect(backend.argsOf('ExportService.Export')[0][0]).toMatchObject({ format: 'bruno' });
    expect(text(fixture)).toContain('Request variables have no equivalent in this format.');
  });

  it('stays open when the save dialog is cancelled', async () => {
    const backend = demoBackend().on('ExportService.Export', { path: '', warnings: [] });
    const fixture = await renderDialog({ workspaceId: 1, folderId: 0, name: 'Payments API' }, 'fr');
    await click(fixture, 'Exporter…');
    expect(backend.argsOf('ExportService.Export')[0][0]).toMatchObject({
      folderId: 0,
      format: 'otter',
      includeSecrets: false,
    });
    expect(text(fixture)).toContain('Exporter « Payments API »');
    expect(text(fixture)).not.toContain('Exporté dans');
  });
});
