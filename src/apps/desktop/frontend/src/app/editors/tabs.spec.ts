import { TestBed } from '@angular/core/testing';
import { RequestDraft } from '@bindings/apps/desktop';

import { backendFailure } from '../../testing/backend';
import { buttons, click, find, render, settle, text, type } from '../../testing/render';
import { demoBackend, fixtures } from '../../testing/workspace';
import { AppSettings } from '../core/settings.store';
import { TabsStore } from '../core/tabs.store';
import { WorkspaceStore } from '../core/workspace.store';
import { Shell } from '../shell/shell';

async function renderShell() {
  const fixture = await render(Shell);
  await TestBed.inject(AppSettings).load();
  await TestBed.inject(WorkspaceStore).refresh();
  await settle(fixture);
  return fixture;
}

type Fixture = Awaited<ReturnType<typeof renderShell>>;
const tabNames = (fixture: Fixture) =>
  buttons(fixture, 'app-tab-bar [role="tab"] .name').map((n) => n.textContent?.trim());
const ctrl = async (fixture: Fixture, key: string) => {
  document.dispatchEvent(new KeyboardEvent('keydown', { key, ctrlKey: true, bubbles: true }));
  await settle(fixture);
};

describe('Tabs', () => {
  it('sends a new request without saving it, then asks where Ctrl+S saves it', async () => {
    const backend = demoBackend()
      .on('SendService.SendDraft', fixtures.responseView())
      .on('TreeService.CreateRequest', 9);
    const fixture = await renderShell();
    const store = TestBed.inject(TabsStore);
    store.openNew('New request');
    await settle(fixture);
    expect(text(fixture)).toContain('Not saved · Ctrl S to choose a folder');
    await type(
      fixture,
      find(fixture, 'app-var-input.url input') as HTMLInputElement,
      'https://api.test/x',
    );
    await new Promise((r) => setTimeout(r, 400)); // the preview's delay
    await settle(fixture);
    expect(backend.argsOf('PreviewService.GetDraftPreview').at(-1)).toMatchObject([
      1,
      { url: 'https://api.test/x' },
    ]);

    await click(fixture, 'Send', 'app-request-editor .send');
    const [[ws, key, draft]] = backend.argsOf('SendService.SendDraft') as [
      [number, number, RequestDraft],
    ];
    expect([ws, key < 0, draft.url]).toEqual([1, true, 'https://api.test/x']);
    expect(backend.called('SendService.GetHistory')).toBe(false);

    await ctrl(fixture, 's');
    expect(find(fixture, 'app-folder-dialog h2').textContent).toBe('Save the request');
    expect(find(fixture, 'app-folder-dialog .btn.primary')).toHaveProperty('disabled', true); // a folder is needed
    await click(fixture, 'customers', 'app-folder-dialog [role="treeitem"]');
    await click(fixture, 'Save', 'app-folder-dialog button');

    expect(backend.argsOf('TreeService.CreateRequest')).toEqual([[1, 'New request']]);
    expect(backend.argsOf('EditorService.SaveRequest')[0]).toMatchObject([
      9,
      { url: 'https://api.test/x' },
    ]);
    expect(store.tabs().map((t) => t.id)).toEqual([9]);
    expect((fixture.nativeElement as HTMLElement).querySelector('app-folder-dialog')).toBeNull();
  });

  it('saves a request as another one: the tab becomes the copy, the original stays', async () => {
    const backend = demoBackend().on('TreeService.CreateRequest', 9);
    const fixture = await renderShell();
    const store = TestBed.inject(TabsStore);
    await store.open('request', 2);
    await settle(fixture);
    store.edit<RequestDraft>('request:2', (d) => ({ ...d, url: 'https://api.test/copy' }));
    await settle(fixture);

    document.dispatchEvent(
      new KeyboardEvent('keydown', { key: 'S', ctrlKey: true, shiftKey: true, bubbles: true }),
    );
    await settle(fixture);
    expect(find(fixture, 'app-folder-dialog h2').textContent).toBe('Save as another request');
    // Starts in the request's own folder, with its name.
    expect(find(fixture, 'app-folder-dialog .btn.primary')).toHaveProperty('disabled', false);
    backend.on('EditorService.GetRequestView', {
      ...fixtures.requestView(),
      id: 9,
      draft: { ...fixtures.requestView().draft, url: 'https://api.test/copy' },
    });
    await click(fixture, 'Save', 'app-folder-dialog button');

    expect(backend.argsOf('TreeService.CreateRequest')).toEqual([[1, 'Create customer']]);
    expect(backend.argsOf('EditorService.SaveRequest')).toEqual([
      [9, expect.objectContaining({ url: 'https://api.test/copy' })],
    ]);
    expect(store.tabs().map((t) => t.id)).toEqual([9]);
    expect(store.active()!.draft).toMatchObject({ url: 'https://api.test/copy' });
  });

  it('previews a request on a click, replaced by the next one; a double click or an edit keeps it', async () => {
    demoBackend();
    const fixture = await renderShell();
    const store = TestBed.inject(TabsStore);
    const row = (key: string) => find(fixture, `[data-row="${key}"]`);
    // The fake answers the same view for every request: tabs are told by id.
    const open = () => store.tabs().map((t) => `${t.id}${t.preview ? ' preview' : ''}`);
    row('folder:1').click();
    await settle(fixture);

    row('request:1').click();
    await settle(fixture);
    expect(open()).toEqual(['1 preview']);
    expect(find(fixture, 'app-tab-bar .tab').classList).toContain('preview');
    row('request:2').click(); // replaces the preview
    await settle(fixture);
    expect(open()).toEqual(['2 preview']);

    row('request:2').dispatchEvent(new MouseEvent('dblclick', { bubbles: true }));
    await settle(fixture);
    expect(open()).toEqual(['2']);
    row('request:1').click(); // a new preview, next to the kept tab
    await settle(fixture);
    expect(open()).toEqual(['2', '1 preview']);

    // Editing keeps it too.
    await type(fixture, find(fixture, 'app-var-input.url input') as HTMLInputElement, '/x');
    expect(open()).toEqual(['2', '1']);
  });

  it('opens a request from the tree, once', async () => {
    const backend = demoBackend();
    const fixture = await renderShell();
    find(fixture, '[data-row="folder:1"]').click();
    await settle(fixture);

    find(fixture, '[data-row="request:2"]').click();
    await settle(fixture);
    find(fixture, '[data-row="request:2"]').click();
    await settle(fixture);

    expect(backend.argsOf('EditorService.GetRequestView')).toEqual([[2]]);
    expect(tabNames(fixture)).toEqual(['Create customer']);
    expect((find(fixture, 'app-var-input.url input') as HTMLInputElement).value).toContain(
      '/v1/customers',
    );
  });

  it('opens a folder editor from the tree menu', async () => {
    const backend = demoBackend();
    const fixture = await renderShell();
    find(fixture, '[data-row="folder:1"]').dispatchEvent(
      new MouseEvent('contextmenu', { bubbles: true, cancelable: true }),
    );
    await settle(fixture);
    await click(fixture, 'Folder variables and headers', '[role="menuitem"]');

    expect(backend.argsOf('EditorService.GetFolderView')).toEqual([[1]]);
    expect(text(fixture)).toContain('Applies to 3 requests and 1 subfolder.');
    expect((find(fixture, 'app-merged-vars tr.local input.mono') as HTMLInputElement).value).toBe(
      'resource',
    );

    await type(
      fixture,
      find(fixture, 'app-merged-headers tr.local app-var-input input') as HTMLInputElement,
      'Bearer {{token}}',
    );
    await click(fixture, 'Save', 'app-folder-editor button');
    expect(backend.argsOf('EditorService.SaveFolder')).toEqual([
      [
        1,
        {
          ...fixtures.folderView().draft,
          headers: [
            { key: 'Authorization', value: 'Bearer {{token}}', ignore: false, enabled: true },
          ],
        },
      ],
    ]);
  });

  it('closes with Ctrl+W, asking first when there are unsaved changes', async () => {
    const backend = demoBackend();
    const fixture = await renderShell();
    const tabs = TestBed.inject(TabsStore);
    await tabs.open('folder', 1);
    await tabs.open('request', 2);
    await settle(fixture);

    await type(fixture, find(fixture, 'app-var-input.url input') as HTMLInputElement, 'changed');
    await ctrl(fixture, 'w');
    expect(text(fixture)).toContain('Save the changes to “Create customer” before closing?');
    await click(fixture, 'Cancel', '[role="alertdialog"] button');
    expect(tabNames(fixture)).toEqual(['customers', 'Create customer']);

    await ctrl(fixture, 'w');
    await click(fixture, 'Save', '[role="alertdialog"] button');
    expect(backend.called('EditorService.SaveRequest')).toBe(true);
    expect(tabNames(fixture)).toEqual(['customers']);

    // A clean tab closes at once; the welcome comes back.
    await ctrl(fixture, 'w');
    expect(tabNames(fixture)).toEqual([]);
    expect(text(fixture)).toContain('Welcome to Otter');
  });

  it('discards unsaved changes when asked to', async () => {
    const backend = demoBackend();
    const fixture = await renderShell();
    await TestBed.inject(TabsStore).open('request', 2);
    await settle(fixture);
    await type(fixture, find(fixture, 'app-var-input.url input') as HTMLInputElement, 'changed');

    await click(fixture, '', 'app-tab-bar .close');
    await click(fixture, 'Don’t save', '[role="alertdialog"] button');

    expect(backend.called('EditorService.SaveRequest')).toBe(false);
    expect(tabNames(fixture)).toEqual([]);
  });

  it('follows Go: refreshes a clean tab, keeps an edited one, closes a deleted one', async () => {
    const backend = demoBackend();
    const fixture = await renderShell();
    const tabs = TestBed.inject(TabsStore);
    await tabs.open('request', 2);
    await tabs.open('folder', 1);
    await settle(fixture);

    backend.on('EditorService.GetRequestView', {
      ...fixtures.requestView(),
      name: 'Create a customer',
    });
    backend.emit('request.changed', 2);
    await settle(fixture);
    expect(tabNames(fixture)).toEqual(['Create a customer', 'customers']);

    backend.on('EditorService.GetRequestView', () => {
      throw backendFailure('NOT_FOUND');
    });
    backend.emit('tree.changed', { workspaceId: 1, folderIds: [1] });
    await settle(fixture);
    expect(tabNames(fixture)).toEqual(['customers']);
  });

  it('never drops unsaved changes when the request changes or goes elsewhere', async () => {
    const backend = demoBackend();
    const fixture = await renderShell();
    const tabs = TestBed.inject(TabsStore);
    await tabs.open('request', 2);
    await settle(fixture);
    const key = 'request:2';
    tabs.edit<RequestDraft>(key, (d) => ({ ...d, url: 'https://mine.test' }));
    await settle(fixture);

    // Changed on disk (a pull): the choice is offered, nothing is overwritten.
    const theirs = {
      ...fixtures.requestView(),
      draft: { ...fixtures.requestView().draft, url: 'https://theirs.test' },
    };
    backend.on('EditorService.GetRequestView', theirs);
    backend.emit('request.changed', 2);
    await settle(fixture);
    expect(text(fixture)).toContain('This request changed elsewhere');
    expect(tabs.active()!.draft).toMatchObject({ url: 'https://mine.test' });

    await click(fixture, 'Take that version');
    expect(tabs.active()!.draft).toMatchObject({ url: 'https://theirs.test' });
    await click(fixture, 'Undo');
    expect(tabs.active()!.draft).toMatchObject({ url: 'https://mine.test' });

    // Changed again, then back to the version the changes started from
    // (a branch switched back): nothing to choose any more.
    backend.on('EditorService.GetRequestView', fixtures.requestView());
    backend.emit('request.changed', 2);
    await settle(fixture);
    expect(text(fixture)).toContain('This request changed elsewhere');
    backend.on('EditorService.GetRequestView', theirs);
    backend.emit('request.changed', 2);
    await settle(fixture);
    expect(text(fixture)).not.toContain('This request changed elsewhere');
    expect(tabs.active()!.draft).toMatchObject({ url: 'https://mine.test' });

    // Deleted elsewhere: the changes stay, as a request not saved yet.
    backend.on('EditorService.GetRequestView', () => {
      throw backendFailure('NOT_FOUND');
    });
    backend.emit('tree.changed', { workspaceId: 1, folderIds: [1] });
    await settle(fixture);
    expect(tabs.active()!.id).toBeLessThan(0);
    expect(tabs.active()!.draft).toMatchObject({ url: 'https://mine.test' });
    expect(text(fixture)).toContain('This request was deleted elsewhere');
  });

  it('keeps the tabs of each workspace apart', async () => {
    const backend = demoBackend();
    const fixture = await renderShell();
    await TestBed.inject(TabsStore).open('request', 2);
    await settle(fixture);

    backend.emit('settings.changed', { ...fixtures.settings(), lastWorkspaceId: 2 });
    await settle(fixture);
    expect(tabNames(fixture)).toEqual([]);
    backend.emit('settings.changed', fixtures.settings());
    await settle(fixture);
    expect(tabNames(fixture)).toEqual(['Create customer']);
  });
});
