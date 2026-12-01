import { ChangeDetectionStrategy, Component, computed, input, output, signal } from '@angular/core';
import { TranslocoDirective } from '@jsverse/transloco';
import { FolderChoice, NodeKind, TreeNode, TreeService } from '@bindings/apps/desktop';

import { FolderPicker } from '../shared/folder-picker';

/** "Move to": picks the folder a node goes into, in a tree of the folders. */
@Component({
  selector: 'app-move-dialog',
  imports: [TranslocoDirective, FolderPicker],
  template: `
    <ng-container *transloco="let t">
      <div class="backdrop" (click)="cancelled.emit()"></div>
      <div
        class="dialog move"
        role="dialog"
        [attr.aria-label]="t('tree.moveTitle', { name: node().name })"
      >
        <h2>{{ t('tree.moveTitle', { name: node().name }) }}</h2>
        <input
          class="input"
          [placeholder]="t('tree.moveFilter')"
          [attr.aria-label]="t('tree.moveFilter')"
          (input)="filter.set($any($event.target).value)"
          (keydown.escape)="cancelled.emit()"
        />
        <app-folder-picker
          [choices]="choices()"
          [selected]="target() ?? -1"
          [allowRoot]="isFolder()"
          [exclude]="isFolder() ? node().id : 0"
          [filter]="filter()"
          [label]="t('tree.moveTitle', { name: node().name })"
          (selectedChange)="target.set($event)"
          (picked)="chosen.emit($event)"
        />
        <div class="dialog-actions">
          <button type="button" class="btn" (click)="cancelled.emit()">
            {{ t('common.cancel') }}
          </button>
          <button
            type="button"
            class="btn primary"
            [disabled]="target() === null"
            (click)="chosen.emit(target()!)"
          >
            {{ t('tree.move') }}
          </button>
        </div>
      </div>
    </ng-container>
  `,
  styles: `
    .move {
      width: 440px;
    }
    h2 {
      margin: 0;
      font-size: var(--text-lg);
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '(document:keydown.escape)': 'cancelled.emit()' },
})
export class MoveDialog {
  readonly node = input.required<TreeNode>();
  readonly workspaceId = input.required<number>();
  readonly chosen = output<number>();
  readonly cancelled = output<void>();

  protected readonly filter = signal('');
  protected readonly choices = signal<FolderChoice[]>([]);
  /** The folder picked, null before a click (0: the root). */
  protected readonly target = signal<number | null>(null);
  protected readonly isFolder = computed(() => this.node().kind === NodeKind.NodeFolder);

  ngOnInit(): void {
    void TreeService.GetFolderChoices(this.workspaceId()).then((list) =>
      this.choices.set(list ?? []),
    );
  }
}
