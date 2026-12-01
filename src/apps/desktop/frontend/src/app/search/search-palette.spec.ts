import { TestBed } from '@angular/core/testing';

import { buttons, click, find, render, settle, text } from '../../testing/render';
import { demoBackend } from '../../testing/workspace';
import { AppSettings } from '../core/settings.store';
import { TabsStore } from '../core/tabs.store';
import { TreeStore } from '../core/tree.store';
import { WorkspaceStore } from '../core/workspace.store';
import { Shell } from '../shell/shell';
import { SEARCH_DEBOUNCE, highlight } from './search-palette';

async function renderShell() {
  const fixture = await render(Shell);
  await TestBed.inject(AppSettings).load();
  await TestBed.inject(WorkspaceStore).refresh();
  await settle(fixture);
  return fixture;
}

type Fixture = Awaited<ReturnType<typeof renderShell>>;
const box = (fixture: Fixture) => find(fixture, 'app-search-palette input') as HTMLInputElement;
const palette = (fixture: Fixture) =>
  (fixture.nativeElement as HTMLElement).querySelector('app-search-palette');
async function openPalette(fixture: Fixture) {
  find(fixture, 'button.search-field').click();
  await settle(fixture);
}
async function search(fixture: Fixture, query: string) {
  const input = box(fixture);
  input.value = query;
  input.dispatchEvent(new Event('input'));
  await new Promise((r) => setTimeout(r, SEARCH_DEBOUNCE + 20));
  await settle(fixture);
}
const key = async (fixture: Fixture, k: string, init: KeyboardEventInit = {}) => {
  box(fixture).dispatchEvent(
    new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true, ...init }),
  );
  await settle(fixture);
};
const options = (fixture: Fixture) =>
  [...(fixture.nativeElement as HTMLElement).querySelectorAll('[role="option"] .name')].map((o) =>
    o.textContent?.trim(),
  );

describe('Search', () => {
  it('opens from the top bar, searches as you type: requests, then folders', async () => {
    const backend = demoBackend();
    const fixture = await renderShell();
    expect(palette(fixture)).toBeNull();
    await openPalette(fixture);
    expect(document.activeElement).toBe(box(fixture));

    const input = box(fixture);
    input.value = 'cu';
    input.dispatchEvent(new Event('input'));
    await search(fixture, 'cust'); // typed before the delay ran out

    expect(backend.argsOf('SearchService.Search')).toEqual([[1, 'cust', 'all']]); // typing fast: one search
    expect(options(fixture)).toEqual(['List customers', 'Create customer', 'customers']);
    expect(
      [...(fixture.nativeElement as HTMLElement).querySelectorAll('.group')].map((g) =>
        g.textContent?.trim(),
      ),
    ).toEqual(['Requests', 'Folders']);
    expect(find(fixture, '.folder-hit .path').textContent).toContain('3 requests');
    expect(find(fixture, '[role="option"].current').textContent).toContain('List customers');
    expect(find(fixture, '.stats').textContent).toMatch(/3 results · \d+ ms/);
    expect(find(fixture, '.keys').textContent).toContain('Workspace Payments API');
    // The query is marked in names and URLs.
    expect(
      [...(fixture.nativeElement as HTMLElement).querySelectorAll('[role="option"] mark')].map(
        (m) => m.textContent,
      ),
    ).toContain('cust');
  });

  it('looks in one place when a filter is picked', async () => {
    const backend = demoBackend();
    const fixture = await renderShell();
    await openPalette(fixture);
    expect(buttons(fixture, '.chip').map((b) => b.textContent?.trim())).toEqual([
      'All',
      'Name',
      'URL',
      'Body',
      'Folders',
    ]);
    await search(fixture, 'cust');
    await click(fixture, 'URL', '.chip');
    await new Promise((r) => setTimeout(r, SEARCH_DEBOUNCE + 20));
    await settle(fixture);

    expect(backend.argsOf('SearchService.Search').at(-1)).toEqual([1, 'cust', 'url']);
    expect(find(fixture, '.chip.active').textContent?.trim()).toBe('URL');
  });

  it('opens a request with Enter: its tab, and the tree down to it', async () => {
    const backend = demoBackend();
    const fixture = await renderShell();
    await openPalette(fixture);
    await search(fixture, 'cust');
    await key(fixture, 'Enter');
    await settle(fixture);

    expect(backend.argsOf('EditorService.GetRequestView')).toEqual([[1]]);
    expect(palette(fixture)).toBeNull();
    expect(backend.argsOf('TreeService.GetChildren')).toContainEqual([1, 1]); // customers loaded
    const tree = TestBed.inject(TreeStore);
    expect(tree.expanded().has(1)).toBe(true);
    expect(tree.selected()).toEqual({ kind: 'request', id: 1 });
    expect(
      TestBed.inject(TabsStore)
        .tabs()
        .map((t) => t.id),
    ).toEqual([1]);
    expect(backend.argsOf('SendService.SendRequest')).toEqual([]);
  });

  it('opens and sends a request with Ctrl+Enter', async () => {
    const backend = demoBackend();
    const fixture = await renderShell();
    await openPalette(fixture);
    await search(fixture, 'cust');
    await key(fixture, 'Enter', { ctrlKey: true });
    await settle(fixture);

    expect(backend.argsOf('SendService.SendRequest').map(([id]) => id)).toEqual([1]);
  });

  it('moves with the arrows, wraps, and closes with Escape', async () => {
    demoBackend();
    const fixture = await renderShell();
    await openPalette(fixture);
    await search(fixture, 'cust');
    await key(fixture, 'ArrowUp');
    expect(find(fixture, '[role="option"].current .name').textContent).toBe('customers'); // no stray spaces
    await key(fixture, 'Escape');
    expect(palette(fixture)).toBeNull();
  });

  it('says when nothing matches', async () => {
    demoBackend().on('SearchService.Search', []);
    const fixture = await renderShell();
    await openPalette(fixture);
    await search(fixture, 'zzz');
    expect(text(fixture)).toContain('Nothing matches “zzz”.');
  });

  it('opens with Shift twice and Ctrl+Shift+F, not Ctrl+K or Ctrl+P', async () => {
    demoBackend();
    const fixture = await renderShell();
    const press = (init: KeyboardEventInit) =>
      document.dispatchEvent(new KeyboardEvent('keydown', { bubbles: true, ...init }));
    const shortcuts: KeyboardEventInit[][] = [
      [
        { key: 'Shift', shiftKey: true },
        { key: 'Shift', shiftKey: true },
      ],
      [{ key: 'F', ctrlKey: true, shiftKey: true }],
    ];
    for (const keys of shortcuts) {
      keys.forEach(press);
      await settle(fixture);
      expect(document.activeElement).toBe(box(fixture));
      await key(fixture, 'Escape');
    }
    for (const k of ['k', 'p']) {
      press({ key: k, ctrlKey: true });
      await settle(fixture);
      expect(palette(fixture)).toBeNull();
    }
  });

  it('does not open on Shift pressed once, or twice around another key', async () => {
    demoBackend();
    const fixture = await renderShell();
    const press = (key: string) =>
      document.dispatchEvent(
        new KeyboardEvent('keydown', { key, shiftKey: key === 'Shift', bubbles: true }),
      );
    press('Shift');
    await settle(fixture);
    expect(palette(fixture)).toBeNull();
    press('A'); // Shift+A: typing a capital
    press('Shift');
    await settle(fixture);
    expect(palette(fixture)).toBeNull();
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
