import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { TranslocoDirective, TranslocoService } from '@jsverse/transloco';
import { SyncFolderChoice } from '@bindings/apps/desktop';

import { errorKey } from '../core/error-key';
import { formatDateTime } from '../core/format';
import { SyncStore } from '../core/sync.store';

/**
 * The synced folder of the open workspace: link one (a Git repository's
 * folder, for instance), see how it stands, unlink it.
 */
@Component({
  selector: 'app-sync-settings',
  imports: [TranslocoDirective],
  template: `
    <ng-container *transloco="let t">
      <section class="card sync">
        @if (sync.current()?.path; as path) {
          <div class="field">
            <span>{{ t('sync.folder') }}</span>
            <code class="path">{{ path }}</code>
            <small>{{ t('sync.linkedHint') }}</small>
          </div>
          @if (sync.current()!.error; as code) {
            <div class="alert" role="alert">{{ t('errors.' + code) }}</div>
          } @else {
            <p class="state ok">
              {{ t('sync.upToDate', { when: when(sync.current()!.at) }) }}
            </p>
          }
          @if (sync.current()!.problems?.length) {
            <div class="alert warn" role="status">
              <p>{{ t('sync.problems') }}</p>
              <ul>
                @for (p of sync.current()!.problems; track p.path) {
                  <li>
                    <code>{{ p.path }}</code> — {{ t('sync.problem.' + p.code) }}
                  </li>
                }
              </ul>
            </div>
          }
          @if (sync.current()!.conflicts?.length) {
            <div class="alert warn" role="status">
              <p>{{ t('sync.conflicts') }}</p>
              <ul>
                @for (c of sync.current()!.conflicts; track c) {
                  <li>
                    <code>{{ c }}</code>
                  </li>
                }
              </ul>
            </div>
          }
          <div class="actions">
            <button type="button" class="btn" [disabled]="sync.busy()" (click)="sync.unlink()">
              {{ t('sync.unlink') }}
            </button>
            <button type="button" class="btn" [disabled]="sync.busy()" (click)="sync.syncNow()">
              {{ t('sync.now') }}
            </button>
          </div>
        } @else if (pending(); as c) {
          <div class="field">
            <span>{{ t('sync.folder') }}</span>
            <code class="path">{{ c.path }}</code>
          </div>
          <div class="alert warn" role="alert">
            {{ t('sync.replaceWarning', { name: c.name || c.path }) }}
          </div>
          <div class="actions">
            <button type="button" class="btn" (click)="pending.set(null)">
              {{ t('common.cancel') }}
            </button>
            <button type="button" class="btn danger" [disabled]="sync.busy()" (click)="link(c)">
              {{ t('sync.replace') }}
            </button>
          </div>
        } @else {
          <p class="intro">{{ t('sync.intro') }}</p>
          <ul class="points">
            <li>{{ t('sync.pointWrite') }}</li>
            <li>{{ t('sync.pointRead') }}</li>
            <li>{{ t('sync.pointSecrets') }}</li>
          </ul>
          @if (refused()) {
            <div class="alert" role="alert">{{ t('errors.SYNC_FOLDER_NOT_EMPTY') }}</div>
          }
          <div class="actions">
            <button type="button" class="btn primary" [disabled]="sync.busy()" (click)="choose()">
              {{ t('sync.choose') }}
            </button>
          </div>
        }
        @if (sync.error(); as err) {
          <div class="alert" role="alert">{{ t(errorKey(err.code), err.params ?? {}) }}</div>
        }
      </section>
    </ng-container>
  `,
  styleUrl: './workspace-settings.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SyncSettings {
  protected readonly sync = inject(SyncStore);
  private readonly transloco = inject(TranslocoService);
  /** A folder holding a collection: replacing the workspace is confirmed first. */
  protected readonly pending = signal<SyncFolderChoice | null>(null);
  protected readonly refused = signal(false);

  protected async choose(): Promise<void> {
    this.refused.set(false);
    const c = await this.sync.choose();
    switch (c?.kind) {
      case 'collection':
        this.pending.set(c);
        break;
      case 'empty':
        await this.link(c);
        break;
      case 'other':
        this.refused.set(true);
        break;
    }
  }

  protected async link(c: SyncFolderChoice): Promise<void> {
    if (await this.sync.link(c.path)) {
      this.pending.set(null);
    }
  }

  protected when(at: number): string {
    return formatDateTime(at, this.transloco.getActiveLang());
  }

  protected errorKey(code: string): string {
    return errorKey(this.transloco, code);
  }
}
