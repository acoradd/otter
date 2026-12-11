import { ComponentFixture, TestBed } from '@angular/core/testing';

import { buttons, click, find, render, settle, text, type } from '../../testing/render';
import { demoBackend } from '../../testing/workspace';
import { AppSettings } from '../core/settings.store';
import { WorkspaceStore } from '../core/workspace.store';
import { Transfer } from '../transfer/transfer';
import { WorkspacePicker } from './workspace-picker';

async function renderPicker() {
  const fixture = await render(WorkspacePicker);
  await TestBed.inject(AppSettings).load();
  await TestBed.inject(WorkspaceStore).refresh();
  await settle(fixture);
  return fixture;
}

async function openMenu(fixture: ComponentFixture<WorkspacePicker>): Promise<void> {
  find(fixture, 'button.picker').click();
  await settle(fixture);
}

/** Opens the menu and picks an item. */
async function menu(fixture: ComponentFixture<WorkspacePicker>, label: string): Promise<void> {
  await openMenu(fixture);
  await click(fixture, label, '[role="menuitem"]');
}

describe('WorkspacePicker', () => {
  it('shows the open workspace and lists the others', async () => {
    demoBackend();
    const fixture = await renderPicker();
    expect(find(fixture, 'button.picker').textContent?.trim()).toBe('Payments API');

    await openMenu(fixture);
    const items = buttons(fixture, '[role="menuitemradio"]');
    expect(items.map((b) => b.textContent?.trim())).toEqual(['Identity', 'Payments API']);
    expect(items.map((b) => b.getAttribute('aria-checked'))).toEqual(['false', 'true']);
    expect(buttons(fixture, '[role="menuitem"]').map((b) => b.textContent?.trim())).toEqual([
      'New workspace',
      'Rename workspace',
      'Workspace settings',
      'Import…',
      'Open a folder…',
      'Export…',
      'Delete workspace',
    ]);
  });

  it('opens another workspace', async () => {
    const backend = demoBackend();
    const fixture = await renderPicker();

    await openMenu(fixture);
    await click(fixture, 'Identity', '[role="menuitemradio"]');

    expect(backend.argsOf('WorkspaceService.OpenWorkspace')).toEqual([[2]]);
    expect(buttons(fixture, '[role="menu"]')).toEqual([]);
  });

  it('creates, renames and deletes a workspace', async () => {
    const backend = demoBackend().on('WorkspaceService.CreateWorkspace', 3);
    const fixture = await renderPicker();
    const input = () => find(fixture, 'app-name-form input') as HTMLInputElement;

    await menu(fixture, 'New workspace');
    await type(fixture, input(), 'Orders');
    await click(fixture, 'Create');

    await menu(fixture, 'Rename workspace');
    expect(input().value).toBe('Payments API');
    await type(fixture, input(), 'Payments');
    await click(fixture, 'Rename');

    await menu(fixture, 'Delete workspace');
    expect(text(fixture)).toContain('Delete “Payments API” and everything in it?');
    await click(fixture, 'Delete');

    expect(backend.argsOf('WorkspaceService.CreateWorkspace')).toEqual([['Orders']]);
    expect(backend.argsOf('WorkspaceService.RenameWorkspace')).toEqual([[1, 'Payments']]);
    expect(backend.argsOf('WorkspaceService.DeleteWorkspace')).toEqual([[1]]);
  });

  it('opens the settings, the import and the export', async () => {
    demoBackend();
    const fixture = await renderPicker();
    const transfer = TestBed.inject(Transfer);
    let settings = 0;
    fixture.componentInstance.workspaceSettings.subscribe(() => settings++);

    await menu(fixture, 'Workspace settings');
    expect(settings).toBe(1);
    expect(buttons(fixture, '[role="menuitem"]')).toEqual([]);

    await menu(fixture, 'Import…');
    expect(transfer.importing()).toEqual({ workspaceId: 1, parentId: 0, paths: [] });
    await menu(fixture, 'Export…');
    expect(transfer.exporting()).toEqual({ workspaceId: 1, folderId: 0, name: 'Payments API' });
  });
});
