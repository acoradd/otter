import { ComponentFixture, TestBed } from '@angular/core/testing';

import { buttons, click, find, render, settle } from '../../testing/render';
import { demoBackend } from '../../testing/workspace';
import { AppSettings } from '../core/settings.store';
import { WorkspaceStore } from '../core/workspace.store';
import { EnvironmentPicker } from './environment-picker';
import { envTone } from './env-tone';

async function renderPicker() {
  const fixture = await render(EnvironmentPicker);
  await TestBed.inject(AppSettings).load();
  await TestBed.inject(WorkspaceStore).refresh();
  await settle(fixture);
  return fixture;
}

async function openMenu(fixture: ComponentFixture<EnvironmentPicker>): Promise<void> {
  find(fixture, 'button.picker').click();
  await settle(fixture);
}

describe('EnvironmentPicker', () => {
  it('shows the active environment and lists them all', async () => {
    demoBackend();
    const fixture = await renderPicker();
    expect(find(fixture, 'button.picker').textContent?.trim()).toBe('dev');

    await openMenu(fixture);
    const items = buttons(fixture, '[role="menuitemradio"]');
    expect(items.map((b) => b.textContent?.trim())).toEqual([
      'No environment',
      'dev',
      'staging',
      'production',
    ]);
    expect(items.map((b) => b.getAttribute('aria-checked'))).toEqual([
      'false',
      'true',
      'false',
      'false',
    ]);
  });

  it('changes the active environment', async () => {
    const backend = demoBackend();
    const fixture = await renderPicker();

    await openMenu(fixture);
    await click(fixture, 'No environment', '[role="menuitemradio"]');

    expect(backend.argsOf('WorkspaceService.SetActiveEnvironment')).toEqual([[1, 0]]);
  });

  it('opens the environment editor', async () => {
    demoBackend();
    const fixture = await renderPicker();
    let manage = 0;
    fixture.componentInstance.manageEnvironments.subscribe(() => manage++);

    await openMenu(fixture);
    await click(fixture, 'Manage environments', '[role="menuitem"]');

    expect(manage).toBe(1);
  });

  it('refetches the workspace when Go says its environments changed', async () => {
    const backend = demoBackend();
    const fixture = await renderPicker();
    const before = backend.argsOf('WorkspaceService.GetWorkspaceView').length;

    backend.emit('environment.changed', 1);
    await settle(fixture);
    backend.emit('environment.changed', 2); // another workspace: ignored
    await settle(fixture);

    expect(backend.argsOf('WorkspaceService.GetWorkspaceView').length).toBe(before + 1);
  });
});

describe('envTone', () => {
  it.each([
    ['prod', 'prod'],
    ['PRD', 'prod'],
    ['production', 'prod'],
    ['préprod', 'staging'],
    ['recette', 'staging'],
    ['REC', 'staging'],
    ['staging', 'staging'],
    ['Local', 'local'],
    ['DEV', 'local'],
    ['sandbox', 'other'],
  ])('%s is %s', (name, tone) => {
    expect(envTone(name)).toBe(tone);
  });
});
