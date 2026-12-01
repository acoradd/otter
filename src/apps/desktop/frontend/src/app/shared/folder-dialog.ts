import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  afterNextRender,
  computed,
  input,
  output,
  signal,
  viewChild,
} from '@angular/core';
import { TranslocoDirective } from '@jsverse/transloco';
import { FolderChoice, TreeService } from '@bindings/apps/desktop';

/** What the folder dialog answers: a name, and the folder it goes in (0: the root). */
export interface FolderAnswer {
  name: string;
  folderId: number;
}

/**
 * Asks for a name and a folder: a new folder, a new request being saved.
 * The folder highlighted in the tree is chosen first.
 */
@Component({
  selector: 'app-folder-dialog',
  imports: [TranslocoDirective],
  template: `
    <ng-container *transloco="let t">
      <div class="backdrop" (click)="cancelled.emit()"></div>
      <form
        class="dialog folder-dialog"
        role="dialog"
        [attr.aria-label]="title()"
        (submit)="submit($event)"
      >
        <h2>{{ title() }}</h2>
        <label class="field">
          <span class="label">{{ t('tree.name') }}</span>
          <input
            #nameField
            class="input"
            name="name"
            [value]="name()"
            (input)="name.set($any($event.target).value)"
          />
        </label>
        <div class="field">
          <span class="label">{{ t('folderDialog.where') }}</span>
          <input
            class="input"
            [placeholder]="t('tree.moveFilter')"
            [attr.aria-label]="t('tree.moveFilter')"
            (input)="filter.set($any($event.target).value)"
          />
          <ul class="choices" role="listbox" [attr.aria-label]="t('folderDialog.where')">
            @if (allowRoot()) {
              <li
                role="option"
                [attr.aria-selected]="chosen() === 0"
                [class.selected]="chosen() === 0"
                (click)="chosen.set(0)"
              >
                {{ t('tree.root') }}
              </li>
            }
            @for (c of shown(); track c.id) {
              <li
                role="option"
                [attr.aria-selected]="chosen() === c.id"
                [class.selected]="chosen() === c.id"
                [attr.title]="c.label"
                (click)="chosen.set(c.id)"
              >
                {{ c.label }}
              </li>
            } @empty {
              @if (loaded()) {
                <li class="none">{{ t('tree.noMatch') }}</li>
              }
            }
          </ul>
        </div>
        @if (error(); as e) {
          <div class="alert" role="alert">{{ e }}</div>
        }
        <div class="dialog-actions">
          <button type="button" class="btn" (click)="cancelled.emit()">
            {{ t('common.cancel') }}
          </button>
          <button type="submit" class="btn primary" [disabled]="!canSubmit()">
            {{ submitLabel() }}
          </button>
        </div>
      </form>
    </ng-container>
  `,
  styles: `
    .folder-dialog {
      width: 480px;
    }
    h2 {
      margin: 0;
      font-size: var(--text-lg);
    }
    .field {
      display: flex;
      flex-direction: column;
      gap: var(--space-1);
    }
    .label {
      font-size: var(--text-sm);
      font-weight: 600;
    }
    .choices {
      height: 240px;
      margin: 0;
      padding: var(--space-1);
      overflow: auto;
      border: 1px solid var(--color-border);
      border-radius: var(--radius);
      list-style: none;
    }
    .choices li {
      padding: var(--space-1) var(--space-2);
      overflow: hidden;
      border-radius: calc(var(--radius) - 2px);
      text-overflow: ellipsis;
      white-space: nowrap;
      cursor: pointer;
    }
    .choices li:hover {
      background: var(--color-hover);
    }
    .choices li.selected {
      background: color-mix(in srgb, var(--color-accent) 18%, transparent);
    }
    .choices .none {
      color: var(--color-text-muted);
      cursor: default;
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '(document:keydown.escape)': 'cancelled.emit()' },
})
export class FolderDialog {
  readonly workspaceId = input.required<number>();
  readonly title = input.required<string>();
  readonly submitLabel = input.required<string>();
  /** The name offered first. */
  readonly initialName = input('');
  /** The folder chosen first, 0 for the root (or none). */
  readonly initialFolder = input(0);
  /** A folder can go at the root; a request cannot. */
  readonly allowRoot = input(false);
  /** A refusal to show, as text. */
  readonly error = input<string | null>(null);
  readonly answered = output<FolderAnswer>();
  readonly cancelled = output<void>();

  protected readonly name = signal('');
  protected readonly filter = signal('');
  protected readonly chosen = signal(0);
  protected readonly loaded = signal(false);
  private readonly choices = signal<FolderChoice[]>([]);
  private readonly nameField = viewChild.required<ElementRef<HTMLInputElement>>('nameField');

  protected readonly shown = computed(() => {
    const q = this.filter().trim().toLowerCase();
    return this.choices()
      .map((c) => ({ id: c.id, label: (c.path ?? []).join(' › ') }))
      .filter((c) => !q || c.label.toLowerCase().includes(q));
  });
  protected readonly canSubmit = computed(
    () => this.name().trim() !== '' && (this.allowRoot() || this.chosen() !== 0),
  );

  constructor() {
    afterNextRender(() => {
      const el = this.nameField().nativeElement;
      el.focus();
      el.select();
    });
  }

  ngOnInit(): void {
    this.name.set(this.initialName());
    this.chosen.set(this.initialFolder());
    void TreeService.GetFolderChoices(this.workspaceId()).then(
      (list) => {
        this.choices.set(list ?? []);
        this.loaded.set(true);
      },
      () => this.loaded.set(true),
    );
  }

  protected submit(event: Event): void {
    event.preventDefault();
    if (this.canSubmit()) {
      this.answered.emit({ name: this.name().trim(), folderId: this.chosen() });
    }
  }
}
