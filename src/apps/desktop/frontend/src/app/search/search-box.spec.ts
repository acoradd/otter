import { TestBed } from '@angular/core/testing';

import { find, render, settle, text } from '../../testing/render';
import { demoBackend } from '../../testing/workspace';
import { AppSettings } from '../core/settings.store';
import { TabsStore } from '../core/tabs.store';
import { TreeStore } from '../core/tree.store';
import { WorkspaceStore } from '../core/workspace.store';
import { Shell } from '../shell/shell';
import { SEARCH_DEBOUNCE, highlight } from './search-box';

async function renderShell() {
  const fixture = await render(Shell);
  await TestBed.inject(AppSettings).load();
  await TestBed.inject(WorkspaceStore).refresh();
  await settle(fixture);
  return fixture;
}

type Fixture = Awaited<ReturnType<typeof renderShell>>;
const box = (fixture: Fixture) => find(fixture, 'app-search-box input') as HTMLInputElement;
async function search(fixture: Fixture, query: string) {
  const input = box(fixture);
  input.value = query;
  input.dispatchEvent(new Event('input'));
  await new Promise((r) => setTimeout(r, SEARCH_DEBOUNCE + 20));
  await settle(fixture);
}
const key = async (fixture: Fixture, k: string) => {
  box(fixture).dispatchEvent(
    new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true }),
  );
  await settle(fixture);
};
const options = (fixture: Fixture) =>
  [...(fixture.nativeElement as HTMLElement).querySelectorAll('[role="option"] .name')].map((o) =>
    o.textContent?.trim(),
  );

describe('Search', () => {
  it('searches the open workspace as you type, and shows hits instead of the tree', async () => {
    const backend = demoBackend();
    const fixture = await renderShell();
    const input = box(fixture);
    input.value = 'cu';
    input.dispatchEvent(new Event('input'));
    await search(fixture, 'cust'); // typed before the delay ran out

    expect(backend.argsOf('SearchService.Search')).toEqual([[1, 'cust']]); // typing fast: one search
    expect(options(fixture)).toEqual(['customers', 'List customers', 'Create customer']);
    expect((fixture.nativeElement as HTMLElement).querySelector('app-tree')).toBeNull();
    expect(find(fixture, '[role="option"].current').textContent).toContain('customers');
    // The query is marked in names and URLs.
    expect(
      [...(fixture.nativeElement as HTMLElement).querySelectorAll('[role="option"] mark')].map(
        (m) => m.textContent,
      ),
    ).toContain('cust');
  });

  it('opens a request with Enter: its tab, and the tree down to it', async () => {
    const backend = demoBackend();
    const fixture = await renderShell();
    await search(fixture, 'cust');
    await key(fixture, 'ArrowDown');
    await key(fixture, 'Enter');
    await settle(fixture);

    expect(backend.argsOf('EditorService.GetRequestView')).toEqual([[1]]);
    expect(box(fixture).value).toBe('');
    expect(backend.argsOf('TreeService.GetChildren')).toContainEqual([1, 1]); // customers loaded
    const tree = TestBed.inject(TreeStore);
    expect(tree.expanded().has(1)).toBe(true);
    expect(tree.selected()).toEqual({ kind: 'request', id: 1 });
    expect(
      TestBed.inject(TabsStore)
        .tabs()
        .map((t) => t.id),
    ).toEqual([1]);
  });

  it('moves with the arrows, wraps, and clears with Escape', async () => {
    demoBackend();
    const fixture = await renderShell();
    await search(fixture, 'cust');
    await key(fixture, 'ArrowUp');
    expect(find(fixture, '[role="option"].current .name').textContent).toBe('Create customer'); // no stray spaces
    await key(fixture, 'Escape');
    expect(box(fixture).value).toBe('');
    expect((fixture.nativeElement as HTMLElement).querySelector('app-tree')).not.toBeNull();
  });

  it('says when nothing matches', async () => {
    demoBackend().on('SearchService.Search', []);
    const fixture = await renderShell();
    await search(fixture, 'zzz');
    expect(text(fixture)).toContain('Nothing matches “zzz”.');
  });

  it('takes the focus with Ctrl+K and Ctrl+P', async () => {
    demoBackend();
    const fixture = await renderShell();
    for (const k of ['k', 'p']) {
      box(fixture).blur();
      document.dispatchEvent(
        new KeyboardEvent('keydown', { key: k, ctrlKey: true, bubbles: true }),
      );
      await settle(fixture);
      expect(document.activeElement).toBe(box(fixture));
    }
  });
});

describe('highlight', () => {
  it('marks every word, case and accents ignored', () => {
    expect(highlight('Créer un CLIENT', 'creer client')).toEqual([
      { text: 'Créer', match: true },
      { text: ' un ', match: false },
      { text: 'CLIENT', match: true },
    ]);
    expect(highlight('abc', '')).toEqual([{ text: 'abc', match: false }]);
  });
});
