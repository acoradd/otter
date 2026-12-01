import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  afterNextRender,
  computed,
  effect,
  inject,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { TranslocoDirective } from '@jsverse/transloco';
import { System } from '@wailsio/runtime';
import { NodeKind, RequestDraft, SearchHit, SearchService } from '@bindings/apps/desktop';

import { SearchFocus } from '../core/search-focus';
import { SendStore } from '../core/send.store';
import { TabsStore } from '../core/tabs.store';
import { TreeStore } from '../core/tree.store';
import { WorkspaceStore } from '../core/workspace.store';

/** Delay between typing and searching, in ms. */
export const SEARCH_DEBOUNCE = 120;

/** A part of a text, marked when it matches the query. */
interface Part {
  text: string;
  match: boolean;
}

/** Splits text around the query's words, case and accents ignored. */
export function highlight(text: string, query: string): Part[] {
  const fold = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase();
  const words = query
    .split(/\s+/)
    .filter((w) => w.length > 0)
    .map(fold);
  if (!words.length) {
    return [{ text, match: false }];
  }
  const folded = fold(text);
  // NFD folding keeps one character per character once marks are gone.
  const marks = new Array(text.length).fill(false);
  if (folded.length === text.length) {
    for (const w of words) {
      for (let i = folded.indexOf(w); i >= 0; i = folded.indexOf(w, i + 1)) {
        marks.fill(true, i, i + w.length);
      }
    }
  }
  const parts: Part[] = [];
  for (let i = 0; i < text.length; i++) {
    const last = parts[parts.length - 1];
    if (last && last.match === marks[i]) {
      last.text += text[i];
    } else {
      parts.push({ text: text[i], match: marks[i] });
    }
  }
  return parts;
}

/** Where a search looks (SearchService.Search). */
export type SearchScope = 'all' | 'name' | 'url' | 'body' | 'folders';

/**
 * The search palette (Shift twice, Ctrl+Shift+F): requests by words of their name, URL and
 * body, or by part of their name or URL; folders by name; or one of these
 * only. Enter opens a hit (the tree opens down to it), Ctrl+Enter opens a
 * request and sends it.
 */
@Component({
  selector: 'app-search-palette',
  imports: [TranslocoDirective],
  templateUrl: './search-palette.html',
  styleUrl: './search-palette.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SearchPalette {
  protected readonly workspaces = inject(WorkspaceStore);
  private readonly tree = inject(TreeStore);
  private readonly tabs = inject(TabsStore);
  private readonly sends = inject(SendStore);
  private readonly focus = inject(SearchFocus);
  private readonly field = viewChild.required<ElementRef<HTMLInputElement>>('field');

  protected readonly scopes: SearchScope[] = ['all', 'name', 'url', 'body', 'folders'];
  protected readonly mod = System.IsMac() ? '⌘' : 'Ctrl';
  readonly query = signal('');
  protected readonly scope = signal<SearchScope>('all');
  protected readonly hits = signal<SearchHit[]>([]);
  protected readonly searched = signal('');
  /** How long the last search took, in ms. */
  protected readonly took = signal(0);
  protected readonly current = signal(0);
  protected readonly requests = computed(() =>
    this.hits().filter((h) => h.kind === NodeKind.NodeRequest),
  );
  protected readonly folders = computed(() =>
    this.hits().filter((h) => h.kind === NodeKind.NodeFolder),
  );
  /** Requests first, then folders: the order of the list and of the arrows. */
  protected readonly ordered = computed(() => [...this.requests(), ...this.folders()]);
  protected readonly parts = highlight;
  protected readonly pathOf = (h: SearchHit) => (h.path ?? []).join(' › ');

  private timer: ReturnType<typeof setTimeout> | undefined;
  private sequence = 0;

  constructor() {
    afterNextRender(() => this.field().nativeElement.focus());
    effect(() => {
      const ws = this.workspaces.currentId();
      const q = this.query().trim();
      const scope = this.scope();
      untracked(() => {
        clearTimeout(this.timer);
        if (!q) {
          this.hits.set([]);
          this.searched.set('');
          return;
        }
        this.timer = setTimeout(() => void this.search(ws, q, scope), SEARCH_DEBOUNCE);
      });
    });
    inject(DestroyRef).onDestroy(() => clearTimeout(this.timer));
  }

  private async search(ws: number, q: string, scope: SearchScope): Promise<void> {
    const seq = ++this.sequence;
    const start = performance.now();
    try {
      const hits = (await SearchService.Search(ws, q, scope)) ?? [];
      if (seq === this.sequence) {
        this.hits.set(hits);
        this.searched.set(q);
        this.took.set(Math.max(1, Math.round(performance.now() - start)));
        this.current.set(0);
      }
    } catch {
      // A failed search shows nothing; typing again retries.
    }
  }

  protected setScope(scope: SearchScope): void {
    this.scope.set(scope);
    this.field().nativeElement.focus();
  }

  protected onKeydown(event: KeyboardEvent): void {
    const n = this.ordered().length;
    switch (event.key) {
      case 'ArrowDown':
        event.preventDefault();
        this.current.set(n ? (this.current() + 1) % n : 0);
        break;
      case 'ArrowUp':
        event.preventDefault();
        this.current.set(n ? (this.current() - 1 + n) % n : 0);
        break;
      case 'Enter': {
        const hit = this.ordered()[this.current()];
        if (hit) {
          event.preventDefault();
          event.stopPropagation(); // not the shell's Ctrl+Enter
          void this.open(hit, event.ctrlKey || event.metaKey);
        }
        break;
      }
      case 'Escape':
        event.stopPropagation();
        this.close();
        break;
    }
  }

  /** Opens a hit: a request in its tab (and sends it), the tree opened down to it. */
  protected async open(hit: SearchHit, send: boolean): Promise<void> {
    const node = { kind: hit.kind, id: hit.id };
    this.close();
    if (hit.kind === NodeKind.NodeRequest) {
      await this.tabs.open('request', hit.id);
      const tab = this.tabs.active();
      if (send && tab?.kind === 'request' && tab.id === hit.id) {
        void this.sends.send(tab.id, tab.draft as RequestDraft);
      }
    }
    await this.tree.reveal(hit.pathIds ?? [], node);
  }

  close(): void {
    this.focus.close();
  }
}
