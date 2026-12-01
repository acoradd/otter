import { TestBed } from '@angular/core/testing';

import { backendFailure } from '../../testing/backend';
import { buttons, click, find, render, settle, text, type } from '../../testing/render';
import { demoBackend, fixtures } from '../../testing/workspace';
import { AppSettings } from '../core/settings.store';
import { WorkspaceStore } from '../core/workspace.store';
import { Environments } from './environments';

async function renderEditor(lang: 'en' | 'fr' = 'en') {
  const fixture = await render(Environments, { lang });
  await TestBed.inject(AppSettings).load();
  await TestBed.inject(WorkspaceStore).refresh();
  await settle(fixture);
  return fixture;
}

const inputs = (fixture: Parameters<typeof find>[0], selector: string) => [
  ...(fixture.nativeElement as HTMLElement).querySelectorAll<HTMLInputElement>(selector),
];

/** Opens the ⋯ menu of the environment and picks an item. */
async function more(fixture: Parameters<typeof find>[0], label: string): Promise<void> {
  find(fixture, 'button[aria-label="More actions"]').click();
  await settle(fixture);
  await click(fixture, label, '[role="menuitem"]');
}

describe('Environments', () => {
  it('shows the active environment and its variables, secrets masked', async () => {
    const backend = demoBackend();
    const fixture = await renderEditor();

    expect(backend.argsOf('WorkspaceService.GetEnvironmentView')).toEqual([[1]]);
    expect(find(fixture, '.nav-item.active').textContent).toContain('dev');
    expect(find(fixture, '.nav-item.active').textContent).toContain('active');
    expect(find(fixture, '.page h1').textContent).toContain('dev');
    expect(inputs(fixture, 'td input.mono[aria-label="Name"]').map((i) => i.value)).toEqual([
      'baseUrl',
      'apiKey',
      'tenant',
    ]);
    const values = inputs(fixture, 'td input.mono[aria-label="Value"]');
    expect(values.map((i) => i.type)).toEqual(['text', 'password', 'text']);

    find(fixture, 'button[aria-label="Show value"]').click();
    await settle(fixture);
    expect(inputs(fixture, 'td input.mono[aria-label="Value"]')[1].type).toBe('text');
  });

  it('saves the edited variables in order, and only when changed', async () => {
    const backend = demoBackend();
    const fixture = await renderEditor();
    const save = () =>
      buttons(fixture).find((b) => b.textContent?.trim() === 'Save') as HTMLButtonElement;
    expect(save().disabled).toBe(true);

    await type(
      fixture,
      inputs(fixture, 'td input.mono[aria-label="Value"]')[0],
      'https://dev2.payments.test',
    );
    buttons(fixture, 'button[aria-label="Remove variable"]')[2].click();
    await click(fixture, 'Add variable');
    await type(fixture, inputs(fixture, 'td input.mono[aria-label="Name"]')[2], 'region');
    expect(text(fixture)).toContain('Unsaved changes');
    await click(fixture, 'Save');

    expect(backend.argsOf('WorkspaceService.SaveEnvironmentVars')).toEqual([
      [
        1,
        [
          {
            key: 'baseUrl',
            value: 'https://dev2.payments.test',
            secret: false,
            enabled: true,
            locked: false,
          },
          { key: 'apiKey', value: 'dev-4f9a2c', secret: true, enabled: true, locked: false },
          { key: 'region', value: '', secret: false, enabled: true, locked: false },
        ],
      ],
    ]);
  });

  it('shows a refused variable name, and reverts', async () => {
    demoBackend().on('WorkspaceService.SaveEnvironmentVars', () => {
      throw backendFailure('INVALID_VAR_KEY', { key: 'base url' });
    });
    const fixture = await renderEditor('fr');

    await type(fixture, inputs(fixture, 'td input.mono[aria-label="Nom"]')[0], 'base url');
    await click(fixture, 'Enregistrer');
    expect(find(fixture, '[role="alert"]').textContent).toContain(
      '« base url » n’est pas un nom de variable valide',
    );

    await click(fixture, 'Annuler', '.page-head > button');
    expect(inputs(fixture, 'td input.mono[aria-label="Nom"]')[0].value).toBe('baseUrl');
  });

  it('creates, renames and deletes an environment', async () => {
    const backend = demoBackend().on('WorkspaceService.CreateEnvironment', 4);
    const fixture = await renderEditor();
    const input = () => find(fixture, 'app-name-form input') as HTMLInputElement;

    await click(fixture, 'New environment');
    await type(fixture, input(), 'qa');
    await click(fixture, 'Create');

    await click(fixture, 'staging', '.nav-item');
    expect(backend.argsOf('WorkspaceService.GetEnvironmentView').at(-1)).toEqual([2]);
    await more(fixture, 'Rename');
    await type(fixture, input(), 'preprod');
    await click(fixture, 'Rename', 'app-name-form button');
    await more(fixture, 'Delete');
    await click(fixture, 'Delete', '.confirm button');

    expect(backend.argsOf('WorkspaceService.CreateEnvironment')).toEqual([[1, 'qa']]);
    expect(backend.argsOf('WorkspaceService.RenameEnvironment')).toEqual([[2, 'preprod']]);
    expect(backend.argsOf('WorkspaceService.DeleteEnvironment')).toEqual([[2]]);
  });

  it('marks a secret it cannot read, and unlocks it when typed again', async () => {
    const view = fixtures.environmentView();
    view.vars![1] = { ...view.vars![1], value: '', locked: true };
    const backend = demoBackend().on('WorkspaceService.GetEnvironmentView', view);
    const fixture = await renderEditor();
    const value = inputs(fixture, 'td input.mono[aria-label="Value"]')[1];
    expect(value.classList).toContain('locked');
    expect(value.placeholder).toBe('Cannot be read here: enter it again');

    await type(fixture, value, 'new-key');
    await click(fixture, 'Save');
    const [[, vars]] = backend.argsOf('WorkspaceService.SaveEnvironmentVars') as [
      [number, { locked: boolean; value: string }[]],
    ];
    expect(vars[1]).toMatchObject({ value: 'new-key', locked: false });
  });

  it('warns when the keyring cannot hold secrets', async () => {
    demoBackend().on('SecretsService.GetSecretsStatus', { available: false });
    const fixture = await renderEditor();
    expect(find(fixture, '[role="alert"]').textContent).toContain('secret values cannot be saved');
  });

  it('invites to create one when the workspace has none', async () => {
    demoBackend().on('WorkspaceService.GetWorkspaceView', {
      ...fixtures.workspaceView(),
      activeEnvironmentId: 0,
      environments: [],
    });
    const fixture = await renderEditor();

    expect(text(fixture)).toContain('No environment yet.');
  });

  it('duplicates an environment and shows the copy', async () => {
    const backend = demoBackend().on('WorkspaceService.DuplicateEnvironment', 9);
    const fixture = await renderEditor();

    await click(fixture, 'Duplicate');

    expect(backend.argsOf('WorkspaceService.DuplicateEnvironment')).toEqual([[1]]);
  });

  it('picks the colour of the dot, or the one the name suggests', async () => {
    const backend = demoBackend();
    const fixture = await renderEditor();
    expect(find(fixture, '.page h1 .env-dot').getAttribute('data-color')).toBe('gray');

    find(fixture, 'button[aria-label="Colour"]').click();
    await settle(fixture);
    expect(buttons(fixture, '.swatch').map((b) => b.getAttribute('aria-label'))).toEqual([
      'Grey',
      'Green',
      'Teal',
      'Blue',
      'Violet',
      'Pink',
      'Red',
      'Orange',
      'Yellow',
    ]);
    await click(fixture, '', '.swatch[aria-label="Violet"]');
    find(fixture, 'button[aria-label="Colour"]').click();
    await settle(fixture);
    await click(fixture, 'Automatic (from the name)', '[role="menuitemradio"]');

    expect(backend.argsOf('WorkspaceService.SetEnvironmentColor')).toEqual([
      [1, 'violet'],
      [1, ''],
    ]);
  });

  it('shows the network settings and the cookies of the workspace', async () => {
    demoBackend();
    const fixture = await renderEditor();

    await click(fixture, 'Network and certificates', '.nav-item');
    expect(find(fixture, '.page h1').textContent).toContain('Network and certificates');
    expect(find(fixture, 'app-workspace-settings').textContent).toContain('Proxy');
    await click(fixture, 'Cookies received', '.nav-item');
    expect(find(fixture, 'app-workspace-settings').textContent).toContain('Keep cookies');
  });
});
