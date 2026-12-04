import { TestBed } from '@angular/core/testing';

import { backendFailure } from '../../testing/backend';
import { buttons, click, find, render, settle, text } from '../../testing/render';
import { demoBackend, updateState } from '../../testing/workspace';
import { AppSettings } from '../core/settings.store';
import { DOWNLOAD_PROGRESS, UpdateStore } from '../core/update.store';
import { WorkspaceStore } from '../core/workspace.store';
import { Shell } from '../shell/shell';

const available = (installable = true) => ({
  ...updateState(),
  status: 'available',
  available: {
    version: '1.1.0',
    notes: '### Features\n- Faster search',
    url: 'https://github.com/acoradd/otter/releases/tag/v1.1.0',
    installable,
  },
});

async function renderShell() {
  const fixture = await render(Shell);
  await TestBed.inject(AppSettings).load();
  await TestBed.inject(WorkspaceStore).refresh();
  await settle(fixture);
  return fixture;
}

describe('Update', () => {
  it('says nothing while up to date', async () => {
    demoBackend();
    const fixture = await renderShell();
    expect(buttons(fixture, '.update-pill')).toEqual([]);
  });

  it('opens by itself when a release is found at launch, once per version', async () => {
    const backend = demoBackend();
    const fixture = await renderShell();
    expect(text(fixture)).not.toContain('Otter 1.1.0 is available');

    // Go's first check, at launch, finds 1.1.0: the dialog opens.
    backend.emit('update.changed', available());
    await settle(fixture);
    expect(text(fixture)).toContain('Otter 1.1.0 is available');
    await click(fixture, 'Later');
    expect(text(fixture)).not.toContain('Otter 1.1.0 is available');

    // The next check finds the same release: the top bar offers it, no dialog.
    backend.emit('update.changed', available());
    await settle(fixture);
    expect(text(fixture)).not.toContain('Otter 1.1.0 is available');
    expect(buttons(fixture, '.update-pill').length).toBe(1);
  });

  it('offers a newer release in the top bar, then installs it with its progress', async () => {
    const backend = demoBackend().on('UpdateService.GetUpdateState', available());
    const fixture = await renderShell();

    await click(fixture, 'Update 1.1.0', '.update-pill');
    expect(text(fixture)).toContain('Otter 1.1.0 is available');
    expect(text(fixture)).toContain('You have 1.0.0.');
    expect(
      buttons(fixture, 'app-update-dialog .notes p').map(
        (p) => `${p.className}: ${p.textContent?.trim()}`,
      ),
    ).toEqual(['heading: Features', 'item: Faster search']);

    backend.on('UpdateService.InstallUpdate', () => {
      backend.emit('update.changed', { ...available(), status: 'installing' });
      backend.emit(DOWNLOAD_PROGRESS, { written: 40, total: 100 });
      return new Promise(() => undefined); // Otter quits and restarts
    });
    await click(fixture, 'Install and restart');
    expect(backend.argsOf('UpdateService.InstallUpdate')).toEqual([[]]);
    expect(find(fixture, '[role="progressbar"]').getAttribute('aria-valuenow')).toBe('40');
    expect(text(fixture)).toContain('Downloading… 40 %');
    expect(
      buttons(fixture, 'app-update-dialog button').every((b) => (b as HTMLButtonElement).disabled),
    ).toBe(true);
  });

  it('shows a failed install, and keeps the offer', async () => {
    demoBackend()
      .on('UpdateService.GetUpdateState', available())
      .on('UpdateService.InstallUpdate', () => {
        throw backendFailure('UPDATE_INSTALL_FAILED');
      });
    const fixture = await renderShell();
    await click(fixture, 'Update 1.1.0', '.update-pill');
    await click(fixture, 'Install and restart');
    expect(find(fixture, '[role="alert"]').textContent).toContain(
      'The update could not be installed',
    );
    await click(fixture, 'Later');
    expect(fixture.nativeElement.querySelector('app-update-dialog')).toBeNull();
    expect(buttons(fixture, '.update-pill')).toHaveLength(1);
  });

  it('sends to the download page when Otter cannot replace itself', async () => {
    const backend = demoBackend().on('UpdateService.GetUpdateState', available(false));
    const fixture = await renderShell();
    await click(fixture, 'Update 1.1.0', '.update-pill');
    expect(text(fixture)).toContain('update it with your package manager');
    expect(buttons(fixture, 'app-update-dialog button').map((b) => b.textContent?.trim())).toEqual([
      'Later',
      'Open the download page',
    ]);
    await click(fixture, 'Open the download page');
    expect(backend.called('UpdateService.InstallUpdate')).toBe(false);
  });

  it('follows Go: a release found later shows at once', async () => {
    const backend = demoBackend();
    const fixture = await renderShell();
    backend.emit('update.changed', available());
    await settle(fixture);
    expect(buttons(fixture, '.update-pill').map((b) => b.textContent?.trim())).toEqual([
      'Update 1.1.0',
    ]);
    expect(TestBed.inject(UpdateStore).available()?.version).toBe('1.1.0');
  });
});
