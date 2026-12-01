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

import { FolderPicker } from './folder-picker';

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
  imports: [TranslocoDirective, FolderPicker],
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
          <app-folder-picker
            [choices]="choices()"
            [selected]="chosen()"
            [allowRoot]="allowRoot()"
            [filter]="filter()"
            [label]="t('folderDialog.where')"
            (selectedChange)="chosen.set($event)"
            (picked)="chosen.set($event); submitNow()"
          />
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
  protected readonly choices = signal<FolderChoice[]>([]);
  private readonly nameField = viewChild.required<ElementRef<HTMLInputElement>>('nameField');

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
    this.submitNow();
  }

  protected submitNow(): void {
    if (this.canSubmit()) {
      this.answered.emit({ name: this.name().trim(), folderId: this.chosen() });
    }
  }
}
