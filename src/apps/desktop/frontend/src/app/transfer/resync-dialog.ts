import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { TranslocoDirective, TranslocoService } from '@jsverse/transloco';
import { ImportService, ResyncAnalysis } from '@bindings/apps/desktop';

import { BackendError, backendError } from '../core/backend-error';
import { errorKey } from '../core/error-key';
import { TransferWarnings } from './warnings';
import { ResyncStart, Transfer } from './transfer';

/**
 * Resynchronizes a folder imported from an OpenAPI URL: the differences
 * first, then "Apply". Requests edited here are never overwritten, those
 * gone from the document are only listed.
 */
@Component({
  selector: 'app-resync-dialog',
  imports: [TranslocoDirective, TransferWarnings],
  templateUrl: './resync-dialog.html',
  styleUrl: './transfer.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '(document:keydown.escape)': 'close()' },
})
export class ResyncDialog {
  private readonly transfer = inject(Transfer);
  private readonly transloco = inject(TranslocoService);
  protected readonly start = this.transfer.resyncing() as ResyncStart;

  protected readonly analysis = signal<ResyncAnalysis | null>(null);
  protected readonly busy = signal(true);
  protected readonly error = signal<BackendError | null>(null);
  protected readonly changes = computed(() => {
    const a = this.analysis();
    return a ? (a.added?.length ?? 0) + (a.updated?.length ?? 0) : 0;
  });

  constructor() {
    void this.load();
  }

  private async load(): Promise<void> {
    try {
      this.analysis.set(await ImportService.AnalyzeResync(this.start.folderId));
    } catch (err) {
      this.error.set(backendError(err));
    } finally {
      this.busy.set(false);
    }
  }

  protected date(ms: number): string {
    return new Date(ms).toLocaleString(this.transloco.getActiveLang());
  }

  protected path(p: string[] | null): string {
    return (p ?? []).join(' / ');
  }

  protected async apply(): Promise<void> {
    const a = this.analysis();
    if (!a) {
      return;
    }
    this.busy.set(true);
    this.error.set(null);
    try {
      await ImportService.ApplyResync(a.token);
      this.close();
    } catch (err) {
      this.error.set(backendError(err));
    } finally {
      this.busy.set(false);
    }
  }

  close(): void {
    this.transfer.resyncing.set(null);
  }

  protected errorKey(code: string): string {
    return errorKey(this.transloco, code);
  }
}
