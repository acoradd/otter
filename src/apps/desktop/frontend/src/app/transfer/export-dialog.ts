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
import {
  EditorService,
  ExportDone,
  ExportRequest,
  ExportService,
  FolderView,
} from '@bindings/apps/desktop';

import { BackendError, backendError } from '../core/backend-error';
import { errorKey } from '../core/error-key';
import { WorkspaceStore } from '../core/workspace.store';
import { TransferWarnings } from './warnings';
import { ExportStart, Transfer } from './transfer';

type Format = 'otter' | 'openapi' | 'bruno' | 'postman';

/**
 * The export dialog: what to export (the workspace, or the folder it was
 * opened on), a format and its options, and where. Go suggests the path;
 * "Browse" asks with the system's dialog.
 */
@Component({
  selector: 'app-export-dialog',
  imports: [TranslocoDirective, TransferWarnings],
  templateUrl: './export-dialog.html',
  styleUrl: './transfer.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '(document:keydown.escape)': 'close()' },
})
export class ExportDialog {
  private readonly transfer = inject(Transfer);
  private readonly transloco = inject(TranslocoService);
  private readonly workspaces = inject(WorkspaceStore);
  protected readonly start = this.transfer.exporting() as ExportStart;
  protected readonly formats: Format[] = ['otter', 'openapi', 'bruno', 'postman'];
  protected readonly content = signal<'workspace' | 'folder'>(
    this.start.folderId ? 'folder' : 'workspace',
  );
  protected readonly format = signal<Format>('otter');
  protected readonly yaml = signal(true);
  protected readonly examples = signal(true);
  protected readonly servers = signal(true);
  protected readonly includeSecrets = signal(false);
  protected readonly path = signal('');
  /** The path was typed or browsed: no longer suggested. */
  private readonly pathChosen = signal(false);
  protected readonly busy = signal(false);
  protected readonly error = signal<BackendError | null>(null);
  protected readonly done = signal<ExportDone | null>(null);
  protected readonly folder = signal<FolderView | null>(null);
  protected readonly openapi = computed(() => this.format() === 'openapi');

  protected readonly workspaceName = computed(() => {
    const id = this.start.workspaceId;
    return this.workspaces.workspaces().find((w) => w.id === id)?.name ?? this.start.name;
  });
  /** Known for the open workspace only. */
  protected readonly workspaceRequests = computed(() => {
    const v = this.workspaces.view();
    return v && v.id === this.start.workspaceId ? v.requests : null;
  });
  protected readonly folderPath = computed(() =>
    (this.folder()?.path ?? [this.start.name]).join(' › '),
  );

  /** What to export and how, the path aside. */
  private readonly what = computed<ExportRequest>(() => ({
    workspaceId: this.start.workspaceId,
    folderId: this.content() === 'folder' ? this.start.folderId : 0,
    format: this.format(),
    includeSecrets: this.includeSecrets(),
    yaml: this.yaml(),
    examples: this.examples(),
    servers: this.servers(),
    path: '',
  }));
  private readonly request = computed<ExportRequest>(() => ({
    ...this.what(),
    path: this.path().trim(),
  }));

  constructor() {
    if (this.start.folderId) {
      void EditorService.GetFolderView(this.start.folderId).then(
        (f) => this.folder.set(f),
        () => undefined,
      );
    }
    // Go suggests where it goes, until the user picks a path.
    effect(() => {
      const r = this.what();
      if (!this.pathChosen()) {
        untracked(() => void this.suggest(r));
      }
    });
  }

  private async suggest(r: ExportRequest): Promise<void> {
    try {
      const p = await ExportService.SuggestExportPath(r);
      if (!this.pathChosen()) {
        this.path.set(p ?? '');
      }
    } catch (err) {
      this.error.set(backendError(err));
    }
  }

  protected setContent(c: 'workspace' | 'folder'): void {
    this.content.set(c);
  }

  protected setFormat(f: Format): void {
    // A path picked for a file does not fit a Bruno folder, and back.
    if ((f === 'bruno') !== (this.format() === 'bruno')) {
      this.pathChosen.set(false);
    }
    this.format.set(f);
  }

  protected setYaml(yaml: boolean): void {
    this.yaml.set(yaml);
  }

  protected editPath(value: string): void {
    this.pathChosen.set(true);
    this.path.set(value);
  }

  protected async browse(): Promise<void> {
    try {
      const p = await ExportService.ChooseExportPath(this.request());
      if (p) {
        this.pathChosen.set(true);
        this.path.set(p);
      }
    } catch (err) {
      this.error.set(backendError(err));
    }
  }

  protected async run(): Promise<void> {
    this.busy.set(true);
    this.error.set(null);
    try {
      const done = await ExportService.Export(this.request());
      if (done?.path) {
        this.done.set(done);
      }
    } catch (err) {
      this.error.set(backendError(err));
    } finally {
      this.busy.set(false);
    }
  }

  close(): void {
    this.transfer.exporting.set(null);
  }

  protected errorKey(code: string): string {
    return errorKey(this.transloco, code);
  }
}
