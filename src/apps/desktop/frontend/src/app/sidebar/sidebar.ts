import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  output,
  signal,
} from '@angular/core';
import { TranslocoDirective } from '@jsverse/transloco';

import { WorkspaceStore } from '../core/workspace.store';
import { Transfer } from '../transfer/transfer';
import { NameForm } from '../shared/name-form';
import { Tree } from '../tree/tree';
import { SearchBox } from '../search/search-box';

type Mode = 'idle' | 'create' | 'rename' | 'delete';

/** The sidebar: workspace selector, environment selector, then the tree. */
@Component({
  selector: 'app-sidebar',
  imports: [TranslocoDirective, NameForm, Tree, SearchBox],
  templateUrl: './sidebar.html',
  styleUrl: './sidebar.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '(document:keydown.escape)': 'menuAt.set(null)' },
})
export class Sidebar {
  protected readonly store = inject(WorkspaceStore);
  readonly manageEnvironments = output<void>();
  readonly workspaceSettings = output<void>();

  private readonly transfer = inject(Transfer);
  protected readonly mode = signal<Mode>('idle');
  /** Where the workspace menu is open, null when closed. */
  protected readonly menuAt = signal<{ right: number; y: number } | null>(null);
  protected readonly view = this.store.view;
  protected readonly currentName = computed(() => this.view()?.name ?? '');

  protected openMenu(event: MouseEvent): void {
    const r = (event.currentTarget as HTMLElement).getBoundingClientRect();
    // Aligned on the button's right edge: the menu opens over the sidebar.
    this.menuAt.set({ right: window.innerWidth - r.right, y: r.bottom + 4 });
  }

  protected menuAction(action: 'rename' | 'settings' | 'import' | 'export' | 'delete'): void {
    this.menuAt.set(null);
    switch (action) {
      case 'settings':
        this.workspaceSettings.emit();
        break;
      case 'import':
        this.transfer.startImport(this.store.currentId());
        break;
      case 'export':
        this.transfer.startExport(this.store.currentId(), 0, this.currentName());
        break;
      default:
        this.mode.set(action);
    }
  }

  protected async openWorkspace(value: string): Promise<void> {
    await this.store.open(Number(value));
  }

  protected async create(name: string): Promise<void> {
    if (await this.store.create(name)) {
      this.mode.set('idle');
    }
  }

  protected async rename(name: string): Promise<void> {
    if (await this.store.rename(this.store.currentId(), name)) {
      this.mode.set('idle');
    }
  }

  protected async delete(): Promise<void> {
    if (await this.store.delete(this.store.currentId())) {
      this.mode.set('idle');
    }
  }

  protected async setEnvironment(value: string): Promise<void> {
    await this.store.setActiveEnvironment(Number(value));
  }
}
