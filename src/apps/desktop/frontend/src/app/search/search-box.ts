import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { TranslocoDirective } from '@jsverse/transloco';
import { NodeKind, SearchHit, SearchService } from '@bindings/apps/desktop';

import { SearchFocus } from '../core/search-focus';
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

/**
 * The search box of the sidebar: requests by words of their name, URL and
 * body, or by part of their name or URL; folders by name. While it holds a
 * query, its results take the place of the tree.
 */
@Component({
  selector: 'app-search-box',
  imports: [TranslocoDirective],
  templateUrl: './search-box.html',
  styleUrl: './search-box.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SearchBox {
  private readonly workspaces = inject(WorkspaceStore);
  private readonly tree = inject(TreeStore);
  private readonly tabs = inject(TabsStore);
  private readonly field = viewChild.required<ElementRef<HTMLInputElement>>('field');

  readonly query = signal('');
  /** The box holds a query: the sidebar shows the results, not the tree. */
  readonly active = computed(() => this.query().trim() !== '');
  protected readonly hits = signal<SearchHit[]>([]);
  protected readonly searched = signal('');
  protected readonly current = signal(0);
  protected readonly isFolder = (h: SearchHit) => h.kind === NodeKind.NodeFolder;
  protected readonly parts = highlight;

  private timer: ReturnType<typeof setTimeout> | undefined;
  private sequence = 0;

  constructor() {
    const focus = inject(SearchFocus);
    effect(() => {
      if (focus.requests() > 0) {
        untracked(() => {
          const el = this.field().nativeElement;
          el.focus();
          el.select();
        });
      }
    });
    effect(() => {
      const ws = this.workspaces.currentId();
      const q = this.query().trim();
      untracked(() => {
        clearTimeout(this.timer);
        if (!q) {
          this.hits.set([]);
          this.searched.set('');
          return;
        }
        this.timer = setTimeout(() => void this.search(ws, q), SEARCH_DEBOUNCE);
      });
    });
    inject(DestroyRef).onDestroy(() => clearTimeout(this.timer));
  }

  private async search(ws: number, q: string): Promise<void> {
    const seq = ++this.sequence;
    try {
      const hits = (await SearchService.Search(ws, q)) ?? [];
      if (seq === this.sequence) {
        this.hits.set(hits);
        this.searched.set(q);
        this.current.set(0);
      }
    } catch {
      // A failed search shows nothing; typing again retries.
    }
  }

  protected onKeydown(event: KeyboardEvent): void {
    const n = this.hits().length;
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
        const hit = this.hits()[this.current()];
        if (hit) {
          event.preventDefault();
          void this.open(hit);
        }
        break;
      }
      case 'Escape':
        this.clear();
        this.field().nativeElement.blur();
        break;
    }
  }

  /** Opens a hit: a request in its tab, the tree opened down to it. */
  protected async open(hit: SearchHit): Promise<void> {
    const node = { kind: hit.kind, id: hit.id };
    this.clear();
    if (hit.kind === NodeKind.NodeRequest) {
      void this.tabs.open('request', hit.id);
    }
    await this.tree.reveal(hit.pathIds ?? [], node);
  }

  clear(): void {
    this.query.set('');
  }
}
