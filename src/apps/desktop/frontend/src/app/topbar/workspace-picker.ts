import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  output,
  signal,
} from '@angular/core';
import { TranslocoDirective } from '@jsverse/transloco';

import { SyncStore } from '../core/sync.store';
import { WorkspaceStore } from '../core/workspace.store';
import { NameForm } from '../shared/name-form';
import { Transfer } from '../transfer/transfer';

type Mode = 'menu' | 'create' | 'rename' | 'delete';

/**
 * The top bar's workspace button and its menu: open another workspace,
 * create, rename or delete one, its settings, import and export.
 */
@Component({
  selector: 'app-workspace-picker',
  imports: [TranslocoDirective, NameForm],
  templateUrl: './workspace-picker.html',
  styleUrl: './picker.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '(document:keydown.escape)': 'close()' },
})
export class WorkspacePicker {
  protected readonly store = inject(WorkspaceStore);
  private readonly sync = inject(SyncStore);
  private readonly transfer = inject(Transfer);
  readonly workspaceSettings = output<void>();

  protected readonly mode = signal<Mode>('menu');
  protected readonly menuAt = signal<{ x: number; y: number } | null>(null);
  protected readonly currentName = computed(
    () =>
      this.store.view()?.name ??
      this.store.workspaces().find((w) => w.id === this.store.currentId())?.name ??
      '',
  );

  protected toggle(event: MouseEvent): void {
    if (this.menuAt()) {
      this.close();
      return;
    }
    const r = (event.currentTarget as HTMLElement).getBoundingClientRect();
    this.mode.set('menu');
    this.menuAt.set({ x: r.left, y: r.bottom + 4 });
  }

  protected close(): void {
    this.menuAt.set(null);
    this.mode.set('menu');
  }

  protected async open(id: number): Promise<void> {
    this.close();
    if (id !== this.store.currentId()) {
      await this.store.open(id);
    }
  }

  protected action(action: 'settings' | 'import' | 'export' | 'openFolder'): void {
    this.close();
    switch (action) {
      case 'settings':
        this.workspaceSettings.emit();
        break;
      case 'import':
        this.transfer.startImport(this.store.currentId());
        break;
      case 'openFolder':
        void this.sync.openFolder();
        break;
      case 'export':
        this.transfer.startExport(this.store.currentId(), 0, this.currentName());
        break;
    }
  }

  protected async create(name: string): Promise<void> {
    if (await this.store.create(name)) {
      this.close();
    }
  }

  protected async rename(name: string): Promise<void> {
    if (await this.store.rename(this.store.currentId(), name)) {
      this.close();
    }
  }

  protected async delete(): Promise<void> {
    if (await this.store.delete(this.store.currentId())) {
      this.close();
    }
  }
}
