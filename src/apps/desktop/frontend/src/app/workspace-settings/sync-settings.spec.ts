import { TestBed } from '@angular/core/testing';
import { SyncStatus } from '@bindings/apps/desktop';

import { click, render, settle, text } from '../../testing/render';
import { demoBackend } from '../../testing/workspace';
import { AppSettings } from '../core/settings.store';
import { WorkspaceStore } from '../core/workspace.store';
import { SyncSettings } from './sync-settings';

const status = (extra: Partial<SyncStatus> = {}): SyncStatus => ({
  workspaceId: 1,
  path: '',
  error: '',
  problems: [],
  conflicts: [],
  added: 0,
  updated: 0,
  moved: 0,
  deleted: 0,
  at: Date.UTC(2026, 11, 11, 9, 30),
  ...extra,
});

async function renderSync(lang: 'en' | 'fr' = 'en') {
  const fixture = await render(SyncSettings, { lang });
  await TestBed.inject(AppSettings).load();
  await TestBed.inject(WorkspaceStore).refresh();
  await settle(fixture);
  return fixture;
}

describe('Synced folder settings', () => {
  it('links an empty folder', async () => {
    const backend = demoBackend()
      .on('SyncService.GetSyncStatus', status())
      .on('SyncService.ChooseSyncFolder', { path: '/repo/api', kind: 'empty', name: '' })
      .on('SyncService.LinkFolder', status({ path: '/repo/api' }));
    const fixture = await renderSync();
    expect(text(fixture)).toContain('Secret values never reach the folder');

    await click(fixture, 'Choose a folder…');
    expect(backend.argsOf('SyncService.LinkFolder')).toEqual([[1, '/repo/api']]);
    expect(text(fixture)).toContain('/repo/api');
    expect(text(fixture)).toContain('In step with the folder');
  });

  it('asks before a folder holding a collection replaces the workspace', async () => {
    const backend = demoBackend()
      .on('SyncService.GetSyncStatus', status())
      .on('SyncService.ChooseSyncFolder', { path: '/repo/api', kind: 'collection', name: 'Shop' })
      .on('SyncService.LinkFolder', status({ path: '/repo/api' }));
    const fixture = await renderSync('fr');
    await click(fixture, 'Choisir un dossier…');
    expect(text(fixture)).toContain('Ce dossier contient la collection « Shop »');
    expect(backend.called('SyncService.LinkFolder')).toBe(false);

    await click(fixture, 'Remplacer et synchroniser');
    expect(backend.argsOf('SyncService.LinkFolder')).toEqual([[1, '/repo/api']]);
  });

  it('refuses a folder holding other files', async () => {
    const backend = demoBackend()
      .on('SyncService.GetSyncStatus', status())
      .on('SyncService.ChooseSyncFolder', { path: '/repo', kind: 'other', name: '' });
    const fixture = await renderSync();
    await click(fixture, 'Choose a folder…');
    expect(text(fixture)).toContain('This folder already holds other files');
    expect(backend.called('SyncService.LinkFolder')).toBe(false);
  });

  it('shows the files it cannot read and the conflicts, and unlinks', async () => {
    const backend = demoBackend().on(
      'SyncService.GetSyncStatus',
      status({
        path: '/repo/api',
        problems: [{ path: 'Users/List users.yml', code: 'CONFLICT_MARKERS' }],
        conflicts: ['Users/Create user.yml'],
      }),
    );
    const fixture = await renderSync();
    expect(text(fixture)).toContain(
      'Users/List users.yml — Git conflict markers: solve the conflict',
    );
    expect(text(fixture)).toContain('the version on disk was kept');

    await click(fixture, 'Stop syncing');
    expect(backend.argsOf('SyncService.UnlinkFolder')).toEqual([[1]]);
    backend.emit('sync.status', status());
    await settle(fixture);
    expect(text(fixture)).toContain('Choose a folder…');
  });
});
