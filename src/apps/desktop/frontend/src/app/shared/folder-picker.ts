import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import { TranslocoDirective } from '@jsverse/transloco';
import { FolderChoice } from '@bindings/apps/desktop';

/** A row of the picker: a folder at its depth. */
interface PickerRow {
  id: number;
  name: string;
  depth: number;
  hasChildren: boolean;
  open: boolean;
}

/**
 * The folders of a workspace as a tree, to pick one: a click selects, the
 * chevron opens, a double click picks. The selected folder's parents are
 * open; a filter shows the matching folders with their parents.
 */
@Component({
  selector: 'app-folder-picker',
  imports: [TranslocoDirective],
  template: `
    <ul class="picker" role="tree" *transloco="let t" [attr.aria-label]="label()">
      @if (allowRoot()) {
        <li
          role="treeitem"
          class="row root"
          [attr.aria-selected]="selected() === 0"
          [class.selected]="selected() === 0"
          (click)="selectedChange.emit(0)"
          (dblclick)="picked.emit(0)"
        >
          <span class="chevron"></span>
          <svg class="icon" viewBox="0 0 12 12" aria-hidden="true">
            <path d="M2 5.5L6 2l4 3.5V10H2z" />
          </svg>
          <span class="name">{{ t('tree.root') }}</span>
        </li>
      }
      @for (r of rows(); track r.id) {
        <li
          role="treeitem"
          class="row"
          [attr.aria-level]="r.depth + 1"
          [attr.aria-expanded]="r.hasChildren ? r.open : null"
          [attr.aria-selected]="selected() === r.id"
          [attr.data-folder]="r.id"
          [class.selected]="selected() === r.id"
          [style.padding-left.px]="6 + r.depth * 16"
          (click)="selectedChange.emit(r.id)"
          (dblclick)="picked.emit(r.id)"
        >
          @if (r.hasChildren && !filtering()) {
            <button
              type="button"
              class="chevron"
              [class.open]="r.open"
              [attr.aria-label]="t(r.open ? 'tree.collapse' : 'tree.expand')"
              (click)="$event.stopPropagation(); toggle(r.id)"
              (dblclick)="$event.stopPropagation()"
            >
              <svg viewBox="0 0 8 8" aria-hidden="true"><path d="M3 1.5L5.5 4 3 6.5" /></svg>
            </button>
          } @else {
            <span class="chevron"></span>
          }
          <svg class="icon" viewBox="0 0 12 12" aria-hidden="true">
            <path d="M1 3.5V10h10V4.5H5.5l-1-1.5H1z" />
          </svg>
          <span class="name">{{ r.name }}</span>
        </li>
      } @empty {
        @if (filtering()) {
          <li class="none">{{ t('tree.noMatch') }}</li>
        }
      }
    </ul>
  `,
  styles: `
    .picker {
      height: 260px;
      margin: 0;
      padding: var(--space-1);
      overflow: auto;
      border: 1px solid var(--color-border);
      border-radius: var(--radius);
      list-style: none;
    }
    .row {
      display: flex;
      align-items: center;
      gap: 4px;
      height: 28px;
      padding-right: var(--space-2);
      border-radius: calc(var(--radius) - 2px);
      cursor: pointer;
      user-select: none;
    }
    .row:hover {
      background: var(--color-hover);
    }
    .row.selected {
      background: color-mix(in srgb, var(--color-accent) 18%, transparent);
    }
    .chevron {
      display: grid;
      place-items: center;
      width: 16px;
      height: 16px;
      flex: none;
      padding: 0;
      border: 0;
      background: transparent;
      color: var(--color-text-muted);
      cursor: pointer;
    }
    .chevron svg {
      width: 8px;
      height: 8px;
      fill: none;
      stroke: currentColor;
      stroke-width: 1.5;
      transition: transform 0.1s;
    }
    .chevron.open svg {
      transform: rotate(90deg);
    }
    .icon {
      width: 13px;
      height: 13px;
      flex: none;
      fill: none;
      stroke: var(--color-text-muted);
      stroke-width: 1.1;
    }
    .name {
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
    }
    .none {
      padding: var(--space-2);
      color: var(--color-text-muted);
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class FolderPicker {
  /** Every folder, in the tree's order (TreeService.GetFolderChoices). */
  readonly choices = input.required<FolderChoice[]>();
  readonly selected = input(0);
  readonly allowRoot = input(false);
  /** A folder left out with its subfolders: the one being moved. */
  readonly exclude = input(0);
  readonly filter = input('');
  readonly label = input('');
  readonly selectedChange = output<number>();
  readonly picked = output<number>();

  private readonly opened = signal<ReadonlySet<number>>(new Set());
  protected readonly filtering = computed(() => this.filter().trim() !== '');

  /** The folders kept: the excluded one and everything under it left out. */
  private readonly kept = computed(() => {
    const ex = this.exclude();
    const gone = new Set<number>();
    return this.choices().filter((c) => {
      if (c.id === ex || gone.has(c.parentId)) {
        gone.add(c.id);
        return false;
      }
      return true;
    });
  });

  private readonly parents = computed(
    () => new Map(this.kept().map((c) => [c.id, c.parentId] as const)),
  );

  protected readonly rows = computed<PickerRow[]>(() => {
    const list = this.kept();
    const withChildren = new Set(list.map((c) => c.parentId));
    const q = this.filter().trim().toLowerCase();
    let visible: (c: FolderChoice) => boolean;
    let open: (id: number) => boolean;
    if (q) {
      // Matching folders and their parents, all open.
      const shown = new Set<number>();
      for (const c of list) {
        if (c.path?.at(-1)?.toLowerCase().includes(q)) {
          for (let id = c.id; id && !shown.has(id); id = this.parents().get(id) ?? 0) {
            shown.add(id);
          }
        }
      }
      visible = (c) => shown.has(c.id);
      open = () => true;
    } else {
      const opened = this.opened();
      open = (id) => opened.has(id);
      visible = (c) => {
        for (let p = c.parentId; p; p = this.parents().get(p) ?? 0) {
          if (!opened.has(p)) {
            return false;
          }
        }
        return true;
      };
    }
    return list.filter(visible).map((c) => ({
      id: c.id,
      name: c.path?.at(-1) ?? '',
      depth: (c.path?.length ?? 1) - 1,
      hasChildren: withChildren.has(c.id),
      open: open(c.id),
    }));
  });

  constructor() {
    // The selected folder shows: its parents open (and itself, to see inside).
    effect(() => {
      const id = this.selected();
      const parents = this.parents();
      untracked(() => {
        if (!parents.has(id)) {
          return;
        }
        const next = new Set(this.opened());
        for (let p = parents.get(id) ?? 0; p; p = parents.get(p) ?? 0) {
          next.add(p);
        }
        this.opened.set(next);
      });
    });
  }

  protected toggle(id: number): void {
    this.opened.update((s) => {
      const next = new Set(s);
      if (!next.delete(id)) {
        next.add(id);
      }
      return next;
    });
  }
}
