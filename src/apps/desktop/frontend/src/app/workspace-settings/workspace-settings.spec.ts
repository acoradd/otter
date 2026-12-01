import { TestBed } from '@angular/core/testing';

import { backendFailure } from '../../testing/backend';
import { click, find, render, settle, text, type } from '../../testing/render';
import { demoBackend, fixtures } from '../../testing/workspace';
import { AppSettings } from '../core/settings.store';
import { WorkspaceStore } from '../core/workspace.store';
import { WorkspaceSettingsPanel } from './workspace-settings';

async function renderPanel(lang: 'en' | 'fr' = 'en', part: 'network' | 'cookies' = 'network') {
  const fixture = await render(WorkspaceSettingsPanel, { lang });
  fixture.componentRef.setInput('part', part);
  await TestBed.inject(AppSettings).load();
  await TestBed.inject(WorkspaceStore).refresh();
  await settle(fixture);
  return fixture;
}

type Fixture = Awaited<ReturnType<typeof renderPanel>>;
const fields = (fixture: Fixture) => [
  ...(fixture.nativeElement as HTMLElement).querySelectorAll<HTMLInputElement>('input.input'),
];
const checks = (fixture: Fixture) => [
  ...(fixture.nativeElement as HTMLElement).querySelectorAll<HTMLInputElement>(
    'input[type="checkbox"]',
  ),
];

describe('Workspace settings', () => {
  it('edits and saves the network settings', async () => {
    const backend = demoBackend().on('EditorService.ChooseFile', '/certs/ca.pem');
    const fixture = await renderPanel();
    expect(text(fixture)).not.toContain('Keep cookies');

    await type(fixture, fields(fixture)[0], 'http://proxy.corp:3128');
    await click(fixture, 'Choose…'); // the first: the CA
    checks(fixture)[0].click(); // accept any certificate
    await settle(fixture);
    expect(text(fixture)).toContain('Unsaved changes');
    await click(fixture, 'Save');

    expect(backend.argsOf('WorkspaceService.SaveWorkspaceSettings')).toEqual([
      [
        1,
        {
          ...fixtures.workspaceSettings(),
          proxyUrl: 'http://proxy.corp:3128',
          caCertPath: '/certs/ca.pem',
          tlsInsecure: true,
        },
      ],
    ]);
    expect(text(fixture)).not.toContain('Unsaved changes');
  });

  it('shows the code Go refuses with, and reverts', async () => {
    demoBackend().on('WorkspaceService.SaveWorkspaceSettings', () => {
      throw backendFailure('INVALID_PROXY', { url: 'proxy' });
    });
    const fixture = await renderPanel('fr');
    await type(fixture, fields(fixture)[0], 'proxy');
    await click(fixture, 'Enregistrer');
    expect(find(fixture, '[role="alert"]').textContent).toContain(
      '« proxy » n’est pas un proxy utilisable',
    );
    await click(fixture, 'Annuler les modifications');
    expect(fields(fixture)[0].value).toBe('');
  });

  it('lists the cookies received and clears them', async () => {
    const backend = demoBackend().on('SendService.GetCookies', [
      { domain: 'api.test', name: 'sid', value: 'abc' },
    ]);
    const fixture = await renderPanel('en', 'cookies');
    expect(
      [...(fixture.nativeElement as HTMLElement).querySelectorAll('tbody td')].map((td) =>
        td.textContent?.trim(),
      ),
    ).toEqual(['api.test', 'sid', 'abc']);
    backend.on('SendService.GetCookies', []);
    await click(fixture, 'Clear cookies');
    expect(backend.argsOf('SendService.ClearCookies')).toEqual([[1]]);
    expect(text(fixture)).toContain('No cookie received since Otter started.');
  });

  it('says when cookies are not kept', async () => {
    demoBackend().on('WorkspaceService.GetWorkspaceSettings', {
      ...fixtures.workspaceSettings(),
      cookieJar: false,
    });
    const fixture = await renderPanel('en', 'cookies');
    expect(text(fixture)).toContain('Cookies are not kept for this workspace.');
  });
});
