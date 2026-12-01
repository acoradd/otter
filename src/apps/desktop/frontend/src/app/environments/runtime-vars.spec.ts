import { TestBed } from '@angular/core/testing';

import { click, find, render, settle, text } from '../../testing/render';
import { demoBackend } from '../../testing/workspace';
import { AppSettings } from '../core/settings.store';
import { WorkspaceStore } from '../core/workspace.store';
import { Environments } from './environments';

async function renderRuntime() {
  const fixture = await render(Environments);
  await TestBed.inject(AppSettings).load();
  await TestBed.inject(WorkspaceStore).refresh();
  await settle(fixture);
  return fixture;
}

describe('Runtime variables', () => {
  it('lists those of the active environment, deletes one or all', async () => {
    const backend = demoBackend().on('WorkspaceService.GetRuntimeVars', [
      { key: 'customerId', value: 'cus_42', setBy: 'Create customer', setAt: Date.now() - 120_000 },
      { key: 'session', value: 'abc', setBy: '', setAt: 0 },
    ]);
    const fixture = await renderRuntime();

    expect(backend.argsOf('WorkspaceService.GetRuntimeVars')).toContainEqual([1, 1]);
    expect(
      [...(fixture.nativeElement as HTMLElement).querySelectorAll('app-runtime-vars tbody tr')].map(
        (r) => [...r.querySelectorAll('td.mono')].map((td) => td.textContent?.trim()).join(' '),
      ),
    ).toEqual(['customerId cus_42', 'session abc']);
    const by = [...(fixture.nativeElement as HTMLElement).querySelectorAll('td.by')].map((td) =>
      td.textContent?.replace(/\s+/g, ' ').trim(),
    );
    expect(by).toEqual(['Create customer · 2 min. ago', 'A deleted request']);
    find(fixture, 'button[aria-label="Delete the runtime variable session"]').click();
    await settle(fixture);
    expect(backend.argsOf('WorkspaceService.DeleteRuntimeVar')).toEqual([[1, 1, 'session']]);
    await click(fixture, 'Clear all');
    expect(backend.argsOf('WorkspaceService.ClearRuntimeVars')).toEqual([[1, 1]]);

    // Go says they changed: refetched.
    const before = backend.argsOf('WorkspaceService.GetRuntimeVars').length;
    backend.emit('runtimeVars.changed', 1);
    await settle(fixture);
    expect(backend.argsOf('WorkspaceService.GetRuntimeVars').length).toBe(before + 1);
  });

  it('explains how a script sets one', async () => {
    demoBackend().on('WorkspaceService.GetRuntimeVars', []);
    const fixture = await renderRuntime();
    expect(text(fixture)).toContain('A script sets one with bru.setVar(name, value).');
  });
});
