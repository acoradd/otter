import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { TranslocoDirective, TranslocoService } from '@jsverse/transloco';
import { ExportDone, ExportService } from '@bindings/apps/desktop';

import { BackendError, backendError } from '../core/backend-error';
import { errorKey } from '../core/error-key';
import { TransferWarnings } from './warnings';
import { ExportStart, Transfer } from './transfer';

type Format = 'otter' | 'openapi' | 'postman' | 'bruno';

/** The export dialog: a format and its options, then the save dialog. */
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
  protected readonly start = this.transfer.exporting() as ExportStart;

  protected readonly formats: Format[] = ['otter', 'openapi', 'postman', 'bruno'];
  protected readonly format = signal<Format>('otter');
  protected readonly yaml = signal(true);
  protected readonly examples = signal(true);
  protected readonly servers = signal(true);
  protected readonly includeSecrets = signal(false);
  protected readonly busy = signal(false);
  protected readonly error = signal<BackendError | null>(null);
  protected readonly done = signal<ExportDone | null>(null);
  protected readonly openapi = computed(() => this.format() === 'openapi');

  protected async run(): Promise<void> {
    this.busy.set(true);
    this.error.set(null);
    try {
      const done = await ExportService.Export({
        workspaceId: this.start.workspaceId,
        folderId: this.start.folderId,
        format: this.format(),
        includeSecrets: this.includeSecrets(),
        yaml: this.yaml(),
        examples: this.examples(),
        servers: this.servers(),
      });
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
