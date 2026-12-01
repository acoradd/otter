import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { TranslocoDirective, TranslocoService } from '@jsverse/transloco';
import { FolderChoice, ImportAnalysis, ImportService, TreeService } from '@bindings/apps/desktop';

import { BackendError, backendError } from '../core/backend-error';
import { errorKey } from '../core/error-key';
import { WorkspaceStore } from '../core/workspace.store';
import { TransferWarnings } from './warnings';
import { ImportStart, Transfer } from './transfer';

type Source = 'file' | 'url' | 'text';

/**
 * The import dialog (docs/specs, section 12): a source, its analysis, then
 * a destination. Nothing is written before "Import".
 */
@Component({
  selector: 'app-import-dialog',
  imports: [TranslocoDirective, TransferWarnings],
  templateUrl: './import-dialog.html',
  styleUrl: './transfer.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '(document:keydown.escape)': 'close()' },
})
export class ImportDialog {
  private readonly transfer = inject(Transfer);
  protected readonly store = inject(WorkspaceStore);
  private readonly transloco = inject(TranslocoService);

  protected readonly sources: Source[] = ['file', 'url', 'text'];
  protected readonly source = signal<Source>('file');
  protected readonly paths = signal<string[]>([]);
  protected readonly url = signal('');
  protected readonly text = signal('');

  protected readonly analysis = signal<ImportAnalysis | null>(null);
  protected readonly busy = signal(false);
  protected readonly error = signal<BackendError | null>(null);
  /** Secret values left empty by the import, shown before closing. */
  protected readonly dropped = signal(0);

  protected readonly target = signal<'new' | 'existing'>('new');
  protected readonly workspaceId = signal(0);
  protected readonly parentId = signal(0);
  protected readonly name = signal('');
  protected readonly keepUrl = signal(true);
  protected readonly folders = signal<FolderChoice[]>([]);

  protected readonly canAnalyze = computed(() => {
    switch (this.source()) {
      case 'file':
        return this.paths().length > 0;
      case 'url':
        return this.url().trim() !== '';
      default:
        return this.text().trim() !== '';
    }
  });
  protected readonly folderLabel = (c: FolderChoice) => (c.path ?? []).join(' / ');

  constructor() {
    const start = this.transfer.importing() as ImportStart;
    this.workspaceId.set(start.workspaceId || this.store.currentId());
    this.parentId.set(start.parentId);
    this.target.set(start.workspaceId ? 'existing' : 'new');
    if (start.paths.length) {
      this.paths.set(start.paths);
      void this.analyze();
    }
    effect(() => {
      const ws = this.target() === 'existing' ? this.workspaceId() : 0;
      untracked(() => void this.loadFolders(ws));
    });
  }

  private async loadFolders(ws: number): Promise<void> {
    if (!ws) {
      this.folders.set([]);
      return;
    }
    try {
      this.folders.set((await TreeService.GetFolderChoices(ws)) ?? []);
    } catch (err) {
      this.error.set(backendError(err));
    }
  }

  protected setSource(s: Source): void {
    this.source.set(s);
    this.reset();
  }

  /** A changed source needs a new analysis. */
  protected reset(): void {
    this.analysis.set(null);
    this.error.set(null);
  }

  protected async chooseFiles(): Promise<void> {
    const paths = (await ImportService.ChooseImportFiles()) ?? [];
    if (paths.length) {
      this.paths.set(paths);
      this.reset();
      await this.analyze();
    }
  }

  protected names(list: string[] | null): string {
    return (list ?? []).join(', ');
  }

  protected fileName(path: string): string {
    return path.split(/[\\/]/).pop() ?? path;
  }

  protected async analyze(): Promise<void> {
    this.busy.set(true);
    this.error.set(null);
    this.analysis.set(null);
    try {
      const s = this.source();
      const a = await ImportService.AnalyzeImport({
        paths: s === 'file' ? this.paths() : [],
        url: s === 'url' ? this.url() : '',
        text: s === 'text' ? this.text() : '',
        workspaceId: this.store.currentId(),
      });
      this.analysis.set(a);
      this.name.set(a?.name ?? '');
    } catch (err) {
      this.error.set(backendError(err));
    } finally {
      this.busy.set(false);
    }
  }

  protected async run(): Promise<void> {
    const a = this.analysis();
    if (!a) {
      return;
    }
    this.busy.set(true);
    this.error.set(null);
    const existing = this.target() === 'existing';
    try {
      const done = await ImportService.RunImport(a.token, {
        workspaceId: existing ? this.workspaceId() : 0,
        parentId: existing ? this.parentId() : 0,
        name: this.name(),
        keepUrl: a.resyncable && this.keepUrl(),
      });
      if (done && done.workspaceId !== this.store.currentId()) {
        await this.store.open(done.workspaceId);
      }
      if (done?.secretsDropped) {
        this.dropped.set(done.secretsDropped);
      } else {
        this.close();
      }
    } catch (err) {
      this.error.set(backendError(err));
    } finally {
      this.busy.set(false);
    }
  }

  close(): void {
    this.transfer.importing.set(null);
  }

  protected errorKey(code: string): string {
    return errorKey(this.transloco, code);
  }
}
