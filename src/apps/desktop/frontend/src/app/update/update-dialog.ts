import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { TranslocoDirective, TranslocoService } from '@jsverse/transloco';

import { errorKey } from '../core/error-key';
import { UpdateStore } from '../core/update.store';
import { readNotes } from './notes';

/** A newer release: its notes, then install it (Otter restarts) or later. */
@Component({
  selector: 'app-update-dialog',
  imports: [TranslocoDirective],
  template: `
    <ng-container *transloco="let t">
      <div class="backdrop" (click)="close()"></div>
      @if (updates.available(); as a) {
        <div
          class="dialog update"
          role="dialog"
          [attr.aria-label]="t('update.title', { version: a.version })"
        >
          <h2>{{ t('update.title', { version: a.version }) }}</h2>
          <p class="current">{{ t('update.current', { version: updates.state()?.current }) }}</p>
          @if (notes().length) {
            <div class="notes">
              @for (b of notes(); track $index) {
                <!-- prettier-ignore -->
                <p [class]="b.kind">@for (p of b.parts; track $index) {@if (p.bold) {<strong>{{ p.text }}</strong>} @else {{{ p.text }}}}</p>
              }
            </div>
          }
          @if (installing()) {
            <div
              class="progress"
              role="progressbar"
              aria-valuemin="0"
              aria-valuemax="100"
              [attr.aria-valuenow]="percent()"
            >
              <span [style.width.%]="percent()"></span>
            </div>
            <p class="hint">
              {{
                t(percent() < 100 ? 'update.downloading' : 'update.installing', {
                  percent: percent(),
                })
              }}
            </p>
          }
          @if (updates.error(); as err) {
            <div class="alert" role="alert">{{ t(errorKey(err.code), err.params ?? {}) }}</div>
          }
          @if (!a.installable) {
            <p class="hint">{{ t('update.notInstallable') }}</p>
          }
          <div class="dialog-actions">
            <button type="button" class="btn" [disabled]="installing()" (click)="close()">
              {{ t('update.later') }}
            </button>
            @if (a.installable) {
              <button
                type="button"
                class="btn primary"
                [disabled]="installing()"
                (click)="updates.install()"
              >
                {{ t('update.install') }}
              </button>
            } @else {
              <button type="button" class="btn primary" (click)="updates.openPage()">
                {{ t('update.openPage') }}
              </button>
            }
          </div>
        </div>
      }
    </ng-container>
  `,
  styles: `
    .update {
      top: calc(var(--topbar-height) + 24px);
      bottom: auto;
      width: min(760px, calc(100vw - 48px));
      max-width: none;
      max-height: calc(100vh - var(--topbar-height) - 48px);
    }
    h2 {
      margin: 0;
      font-size: var(--text-lg);
    }
    .current,
    .hint {
      margin: 0;
      font-size: var(--text-sm);
      color: var(--color-text-muted);
    }
    .notes {
      flex: 1 1 auto;
      min-height: 120px;
      max-height: 60vh;
      margin: 0;
      padding: var(--space-3);
      overflow: auto;
      border: 1px solid var(--color-border);
      border-radius: var(--radius);
      background: var(--color-bg);
      font-size: var(--text-sm);
    }
    .notes p {
      margin: 0 0 var(--space-1);
    }
    .notes .heading {
      margin-top: var(--space-2);
      font-weight: 600;
    }
    .notes .heading:first-child {
      margin-top: 0;
    }
    .notes .item {
      position: relative;
      padding-left: var(--space-4);
    }
    .notes .item::before {
      content: '•';
      position: absolute;
      left: var(--space-1);
      color: var(--color-text-muted);
    }
    .progress {
      height: 6px;
      overflow: hidden;
      border-radius: 3px;
      background: var(--color-surface-2);
    }
    .progress span {
      display: block;
      height: 100%;
      background: var(--color-accent);
      transition: width 0.2s;
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '(document:keydown.escape)': 'close()' },
})
export class UpdateDialog {
  protected readonly updates = inject(UpdateStore);
  protected readonly notes = computed(() => readNotes(this.updates.available()?.notes ?? ''));
  private readonly transloco = inject(TranslocoService);

  protected installing(): boolean {
    return this.updates.state()?.status === 'installing';
  }

  protected percent(): number {
    return Math.round(this.updates.progress() * 100);
  }

  protected close(): void {
    if (!this.installing()) {
      this.updates.open.set(false);
    }
  }

  protected errorKey(code: string): string {
    return errorKey(this.transloco, code);
  }
}
