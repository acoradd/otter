import { TestBed } from '@angular/core/testing';

import { render, settle } from '../../testing/render';
import { demoBackend, fixtures } from '../../testing/workspace';
import { Shell } from '../shell/shell';
import { AppSettings } from './settings.store';
import { SESSION_DEBOUNCE } from './session.store';
import { TabsStore } from './tabs.store';
import { TreeStore } from './tree.store';
import { WorkspaceStore } from './workspace.store';

async function renderShell() {
  const fixture = await render(Shell);
  await TestBed.inject(AppSettings).load();
  await TestBed.inject(WorkspaceStore).refresh();
  await settle(fixture, 6);
  return fixture;
}

const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));

describe('Session', () => {
  it('gives the workspace back as it was left: tabs, changes, new requests, folders', async () => {
    const edited = { ...fixtures.requestView().draft, url: '{{baseUrl}}/v2/customers' };
    const draft = { ...fixtures.requestView().draft, url: 'https://api.test/new' };
    const backend = demoBackend().on('WorkspaceService.GetSession', {
      tabs: [
        { kind: 'request', id: 2, preview: false, request: edited },
        { kind: 'request', id: -4, preview: false, name: 'Draft', request: draft },
        { kind: 'folder', id: 1, preview: false },
        { kind: 'request', id: 99, preview: true }, // gone since
      ],
      active: 'request:-4',
      expanded: [1],
    });
    backend.on('EditorService.GetRequestView', (id: number) => {
      if (id === 99) {
        throw { code: 'NOT_FOUND' };
      }
      return fixtures.requestView();
    });
    const fixture = await renderShell();

    expect(backend.argsOf('WorkspaceService.GetSession')).toEqual([[1]]);
    const tabs = TestBed.inject(TabsStore);
    expect(tabs.tabs().map((t) => [t.kind, t.id < 0 ? 'new' : t.id])).toEqual([
      ['request', 2],
      ['request', 'new'],
      ['folder', 1],
    ]);
    expect((tabs.tabs()[0].draft as { url: string }).url).toBe('{{baseUrl}}/v2/customers');
    expect(tabs.active()?.name).toBe('Draft');
    expect(TestBed.inject(TreeStore).expanded().has(1)).toBe(true);
    fixture.destroy();
  });

  it('saves what the workspace shows, a moment after each change', async () => {
    const backend = demoBackend();
    const fixture = await renderShell();
    await TestBed.inject(TabsStore).open('request', 2, { preview: true });
    TestBed.inject(TreeStore).setExpanded(1, true);
    await settle(fixture);
    await wait(SESSION_DEBOUNCE + 50);
    await settle(fixture);

    expect(backend.argsOf('WorkspaceService.SaveSession').at(-1)).toEqual([
      1,
      {
        tabs: [{ kind: 'request', id: 2, preview: true, name: '', request: null, folder: null }],
        active: 'request:2',
        expanded: [1],
      },
    ]);
  });
});
