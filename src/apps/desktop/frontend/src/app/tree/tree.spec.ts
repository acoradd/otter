import { TestBed } from '@angular/core/testing';
import { NodeKind } from '@bindings/apps/desktop';

import { backendFailure } from '../../testing/backend';
import { buttons, click, drag, find, render, settle, text, type } from '../../testing/render';
import { demoBackend, fixtures } from '../../testing/workspace';
import { AppSettings } from '../core/settings.store';
import { TabsStore } from '../core/tabs.store';
import { WorkspaceStore } from '../core/workspace.store';
import { Transfer } from '../transfer/transfer';
import { Tree } from './tree';

async function renderTree(lang: 'en' | 'fr' = 'en') {
  const fixture = await render(Tree, { lang });
  await TestBed.inject(AppSettings).load();
  await TestBed.inject(WorkspaceStore).refresh();
  await settle(fixture);
  return fixture;
}

type Fixture = Awaited<ReturnType<typeof renderTree>>;

const row = (fixture: Fixture, key: string) => find(fixture, `[data-row="${key}"]`);
const rowNames = (fixture: Fixture) =>
  buttons(fixture, '[role="treeitem"]').map((r) =>
    [r.querySelector('.method')?.textContent, r.querySelector('.name')?.textContent]
      .filter(Boolean)
      .join(' ')
      .trim(),
  );

async function expand(fixture: Fixture, key: string) {
  row(fixture, key).click();
  await settle(fixture);
}

async function contextMenu(fixture: Fixture, el: HTMLElement) {
  el.dispatchEvent(
    new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 10, clientY: 10 }),
  );
  await settle(fixture);
}

describe('Tree', () => {
  it('shows the root folders and loads a folder only when it is expanded', async () => {
    const backend = demoBackend();
    const fixture = await renderTree();

    expect(rowNames(fixture)).toEqual(['customers', 'payments', 'webhooks']);
    expect(backend.argsOf('TreeService.GetChildren')).toEqual([[1, 0]]);

    await expand(fixture, 'folder:1');
    expect(backend.argsOf('TreeService.GetChildren')).toEqual([
      [1, 0],
      [1, 1],
    ]);
    expect(rowNames(fixture)).toEqual([
      'customers',
      'cards',
      'GET List customers',
      'POST Create customer',
      'payments',
      'webhooks',
    ]);
    expect(row(fixture, 'request:2').querySelector('.method')?.classList).toContain('method-post');

    // Collapsing then expanding again uses the cache.
    await expand(fixture, 'folder:1');
    await expand(fixture, 'folder:1');
    expect(backend.argsOf('TreeService.GetChildren')).toHaveLength(2);
    expect(row(fixture, 'folder:1').getAttribute('aria-expanded')).toBe('true');
  });

  it('highlights the active tab, and locates it: folders opened, focus in the tree', async () => {
    demoBackend();
    const fixture = await renderTree();
    const locate = find(
      fixture,
      'button[title="Locate the open request in the tree"]',
    ) as HTMLButtonElement;
    expect(locate.disabled).toBe(true); // no tab open

    await TestBed.inject(TabsStore).open('request', 2);
    await settle(fixture);
    expect(locate.disabled).toBe(false);
    expect(buttons(fixture, '[data-row="request:2"]').length).toBe(0); // its folder is closed

    locate.click();
    await settle(fixture);
    await new Promise((r) => setTimeout(r));
    await settle(fixture);
    expect(row(fixture, 'folder:1').getAttribute('aria-expanded')).toBe('true');
    expect(row(fixture, 'request:2').classList).toContain('active');
    expect(row(fixture, 'request:2').classList).toContain('selected');
    expect(buttons(fixture, '.row.active').length).toBe(1);
    expect(document.activeElement?.getAttribute('role')).toBe('tree');

    // Selecting another row leaves the active tab's highlighted.
    row(fixture, 'folder:2').click();
    await settle(fixture);
    expect(row(fixture, 'request:2').classList).toContain('active');
    expect(row(fixture, 'request:2').classList).not.toContain('selected');
  });

  it('refetches only the loaded folders Go says changed', async () => {
    const backend = demoBackend();
    const fixture = await renderTree();
    await expand(fixture, 'folder:1');

    backend.emit('tree.changed', { workspaceId: 1, folderIds: [1, 2] });
    await settle(fixture);
    backend.emit('tree.changed', { workspaceId: 2, folderIds: [0] });
    await settle(fixture);

    expect(backend.argsOf('TreeService.GetChildren')).toEqual([
      [1, 0],
      [1, 1],
      [1, 1],
    ]);
  });

  it('creates a folder and a request from the menu, then names them in place', async () => {
    const backend = demoBackend()
      .on('TreeService.CreateFolder', 9)
      .on('TreeService.CreateRequest', 20);
    const fixture = await renderTree();

    await contextMenu(fixture, row(fixture, 'folder:3'));
    await click(fixture, 'New request', '[role="menuitem"]');
    expect(backend.argsOf('TreeService.CreateRequest')).toEqual([[3, 'New request']]);

    await contextMenu(fixture, find(fixture, 'cdk-virtual-scroll-viewport'));
    expect(buttons(fixture, '[role="menuitem"]').map((b) => b.textContent?.trim())).toEqual([
      'New folder',
      'Import…',
    ]);
    await click(fixture, 'New folder', '[role="menuitem"]');
    expect(backend.argsOf('TreeService.CreateFolder')).toEqual([[1, 0, 'New folder']]);
  });

  it('imports, exports and resynchronizes folders from the menu', async () => {
    const root = fixtures.tree().get(0)!;
    root[2] = { ...root[2], synced: true }; // webhooks: imported from an OpenAPI URL
    demoBackend().on('TreeService.GetChildren', (_ws: number, folder: number) =>
      folder === 0 ? root : (fixtures.tree().get(folder) ?? []),
    );
    const fixture = await renderTree();
    const transfer = TestBed.inject(Transfer);
    expect(row(fixture, 'folder:3').querySelector('svg.synced')?.getAttribute('aria-label')).toBe(
      'Imported from an OpenAPI URL',
    );
    expect(row(fixture, 'folder:2').querySelector('svg.synced')).toBeNull();

    await contextMenu(fixture, row(fixture, 'folder:2'));
    const items = buttons(fixture, '[role="menuitem"]').map((b) => b.textContent?.trim());
    expect(items).toContain('Import here…');
    expect(items).toContain('Export this folder…');
    expect(items).not.toContain('Resynchronize…');
    await click(fixture, 'Import here…', '[role="menuitem"]');
    expect(transfer.importing()).toEqual({ workspaceId: 1, parentId: 2, paths: [] });

    await contextMenu(fixture, row(fixture, 'folder:3'));
    await click(fixture, 'Export this folder…', '[role="menuitem"]');
    expect(transfer.exporting()).toEqual({ workspaceId: 1, folderId: 3, name: 'webhooks' });
    await contextMenu(fixture, row(fixture, 'folder:3'));
    await click(fixture, 'Resynchronize…', '[role="menuitem"]');
    expect(transfer.resyncing()).toEqual({ folderId: 3, name: 'webhooks' });
    expect(transfer.exporting()).toBeNull();
  });

  it('renames in place with F2 and Enter', async () => {
    const backend = demoBackend();
    const fixture = await renderTree();
    row(fixture, 'folder:2').click();
    await settle(fixture);

    find(fixture, 'cdk-virtual-scroll-viewport').dispatchEvent(
      new KeyboardEvent('keydown', { key: 'F2', bubbles: true }),
    );
    await settle(fixture);
    const input = find(fixture, '.rename input') as HTMLInputElement;
    expect(input.value).toBe('payments');
    await type(fixture, input, 'billing');
    input.form!.requestSubmit();
    await settle(fixture);

    expect(backend.argsOf('TreeService.RenameNode')).toEqual([[NodeKind.NodeFolder, 2, 'billing']]);
  });

  it('duplicates with a translated name', async () => {
    const backend = demoBackend();
    const fixture = await renderTree('fr');

    await contextMenu(fixture, row(fixture, 'folder:2'));
    await click(fixture, 'Dupliquer', '[role="menuitem"]');

    expect(backend.argsOf('TreeService.DuplicateNode')).toEqual([
      [NodeKind.NodeFolder, 2, 'payments (copie)'],
    ]);
  });

  it('deletes after a confirmation', async () => {
    const backend = demoBackend();
    const fixture = await renderTree();

    await contextMenu(fixture, row(fixture, 'folder:1'));
    await click(fixture, 'Delete', '[role="menuitem"]');
    expect(text(fixture)).toContain('Delete the folder “customers” and everything in it?');
    await click(fixture, 'Cancel', '[role="alertdialog"] button');
    expect(backend.called('TreeService.DeleteNode')).toBe(false);

    row(fixture, 'folder:1').click();
    await settle(fixture);
    find(fixture, 'cdk-virtual-scroll-viewport').dispatchEvent(
      new KeyboardEvent('keydown', { key: 'Delete', bubbles: true }),
    );
    await settle(fixture);
    await click(fixture, 'Delete', '[role="alertdialog"] button');
    expect(backend.argsOf('TreeService.DeleteNode')).toEqual([[NodeKind.NodeFolder, 1]]);
  });

  it('moves a request into a folder by dragging it', async () => {
    const backend = demoBackend();
    const fixture = await renderTree();
    await expand(fixture, 'folder:1');

    await drag(fixture, row(fixture, 'request:1'), row(fixture, 'folder:2'));

    expect(backend.argsOf('TreeService.MoveNode')).toEqual([[NodeKind.NodeRequest, 1, 2, -1]]);
  });

  it('refuses to drag a folder into itself, and shows the code Go returns', async () => {
    const backend = demoBackend().on('TreeService.MoveNode', () => {
      throw backendFailure('FOLDER_CYCLE');
    });
    const fixture = await renderTree();
    await expand(fixture, 'folder:1');

    await drag(fixture, row(fixture, 'folder:1'), row(fixture, 'folder:4'));
    expect(backend.called('TreeService.MoveNode')).toBe(false);

    await drag(fixture, row(fixture, 'folder:2'), row(fixture, 'folder:3'));
    expect(backend.argsOf('TreeService.MoveNode')).toEqual([[NodeKind.NodeFolder, 2, 3, -1]]);
    expect(TestBed.inject(WorkspaceStore).error()).toEqual({ code: 'FOLDER_CYCLE' });
  });

  it('moves through "Move to": a tree of the folders, filtered by name', async () => {
    const backend = demoBackend();
    const fixture = await renderTree();
    await expand(fixture, 'folder:1');

    await contextMenu(fixture, row(fixture, 'request:2'));
    await click(fixture, 'Move to…', '[role="menuitem"]');
    expect(backend.argsOf('TreeService.GetFolderChoices')).toEqual([[1]]);
    const items = () =>
      buttons(fixture, 'app-move-dialog [role="treeitem"]').map(
        (b) =>
          `${b.getAttribute('aria-level') ?? 'root'} ${b.querySelector('.name')?.textContent?.trim()}`,
      );
    // Requests live in folders: no root. Folders closed, but the tree shows.
    expect(items()).toEqual(['1 customers', '1 payments', '1 webhooks']);
    await click(fixture, '', 'app-move-dialog [aria-label="Expand"]');
    expect(items()).toEqual(['1 customers', '2 cards', '1 payments', '1 webhooks']);
    await type(fixture, find(fixture, 'app-move-dialog input') as HTMLInputElement, 'CARD');
    expect(items()).toEqual(['1 customers', '2 cards']); // with its parent
    await click(fixture, 'cards', 'app-move-dialog [role="treeitem"]');
    await click(fixture, 'Move', 'app-move-dialog .btn.primary');

    expect(backend.argsOf('TreeService.MoveNode')).toEqual([[NodeKind.NodeRequest, 2, 4, -1]]);
  });

  it('moves a folder anywhere but inside itself', async () => {
    demoBackend();
    const fixture = await renderTree();
    await contextMenu(fixture, row(fixture, 'folder:1'));
    await click(fixture, 'Move to…', '[role="menuitem"]');
    const names = buttons(fixture, 'app-move-dialog [role="treeitem"] .name').map((n) =>
      n.textContent?.trim(),
    );
    expect(names).toEqual(['Workspace root', 'payments', 'webhooks']);
  });

  it('invites to create the first folder of an empty workspace', async () => {
    const backend = demoBackend()
      .on('TreeService.GetChildren', [])
      .on('TreeService.CreateFolder', 1);
    const fixture = await renderTree();

    expect(text(fixture)).toContain('No folders yet.');
    await click(fixture, 'New folder', '.first button');
    expect(backend.argsOf('TreeService.CreateFolder')).toEqual([[1, 0, 'New folder']]);
  });

  it('keeps the fixtures in step with the tree the fake Go serves', () => {
    expect([...fixtures.tree().keys()]).toEqual([0, 1, 4]);
  });

  it('opens a new request, asks where a new folder goes, and collapses all from the toolbar', async () => {
    const backend = demoBackend().on('TreeService.CreateFolder', 98);
    const fixture = await renderTree();
    const tool = (label: string) =>
      find(fixture, `.toolbar button[aria-label="${label}"]`) as HTMLButtonElement;
    expect(tool('Collapse all').disabled).toBe(true);

    // "+": a request not saved yet, in no folder.
    tool('New request').click();
    await settle(fixture);
    const tab = TestBed.inject(TabsStore).active()!;
    expect([tab.id < 0, tab.name, tab.path]).toEqual([true, 'New request', []]);
    expect(backend.called('TreeService.CreateRequest')).toBe(false);

    // A new folder: in the highlighted folder, first.
    await expand(fixture, 'folder:1');
    tool('New folder').click();
    await settle(fixture);
    expect(find(fixture, 'app-folder-dialog [aria-selected="true"]').textContent).toContain(
      'customers',
    );
    await type(
      fixture,
      find(fixture, 'app-folder-dialog input[name="name"]') as HTMLInputElement,
      'admin',
    );
    await click(fixture, 'Create', 'app-folder-dialog button');
    expect(backend.argsOf('TreeService.CreateFolder')).toEqual([[1, 1, 'admin']]);
    expect((fixture.nativeElement as HTMLElement).querySelector('app-folder-dialog')).toBeNull();

    tool('Collapse all').click();
    await settle(fixture);
    expect(rowNames(fixture)).toEqual(['customers', 'payments', 'webhooks']);
  });

  it('shows request URLs when asked, without renaming them', async () => {
    demoBackend().on('SettingsService.GetSettings', { ...fixtures.settings(), treeLabel: 'url' });
    const fixture = await renderTree();
    await expand(fixture, 'folder:1');

    // A request without a URL keeps its name.
    expect(rowNames(fixture)).toContain('GET List customers');
    expect(rowNames(fixture)).toContain('POST {{baseUrl}}/v1/customers?expand=cards');
    await contextMenu(fixture, row(fixture, 'request:2'));
    expect(buttons(fixture, '[role="menuitem"]').map((b) => b.textContent?.trim())).not.toContain(
      'Rename',
    );
  });
});
