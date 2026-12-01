import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  effect,
  inject,
  input,
  signal,
  untracked,
} from '@angular/core';
import { TranslocoDirective, TranslocoService } from '@jsverse/transloco';
import { Events } from '@wailsio/runtime';
import { RuntimeVarRow, WorkspaceService } from '@bindings/apps/desktop';

import { WorkspaceStore } from '../core/workspace.store';

/**
 * The runtime variables of the open workspace for an environment: set by
 * post-request scripts, they win over every other definition. Each shows
 * the request whose script set it, and when.
 */
@Component({
  selector: 'app-runtime-vars',
  imports: [TranslocoDirective],
  template: `
    <section class="card" *transloco="let t">
      <div class="card-head">
        <h2>
          {{ t('runtime.title') }}
          <span class="sub">{{ t('runtime.subtitle') }}</span>
        </h2>
        <span class="hint"></span>
        @if (vars().length) {
          <button type="button" class="btn small" (click)="clear()">
            {{ t('runtime.clear') }}
          </button>
        }
      </div>
      @if (vars().length) {
        <table class="grid-table">
          <thead>
            <tr>
              <th>{{ t('editor.varName') }}</th>
              <th>{{ t('editor.value') }}</th>
              <th class="col-by">{{ t('runtime.setBy') }}</th>
              <th class="col-actions">
                <span class="sr-only">{{ t('common.actions') }}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            @for (v of vars(); track v.key) {
              <tr>
                <td class="mono">{{ v.key }}</td>
                <td class="mono value" [attr.title]="v.value">{{ v.value }}</td>
                <td class="col-by by">
                  {{ v.setBy || t('runtime.deletedRequest') }}
                  @if (v.setAt) {
                    · {{ ago(v.setAt) }}
                  }
                </td>
                <td class="col-actions">
                  <button
                    type="button"
                    class="icon-btn"
                    [attr.aria-label]="t('editor.deleteRuntime', { name: v.key })"
                    [attr.title]="t('editor.deleteRuntime', { name: v.key })"
                    (click)="remove(v.key)"
                  >
                    <svg viewBox="0 0 12 12" aria-hidden="true">
                      <path d="M2 2l8 8M10 2l-8 8" />
                    </svg>
                  </button>
                </td>
              </tr>
            }
          </tbody>
        </table>
      } @else {
        <p class="empty none">{{ t('runtime.none') }}</p>
      }
    </section>
  `,
  styles: `
    .sub {
      margin-left: var(--space-1);
      font-weight: 400;
      color: var(--color-text-muted);
    }
    .btn.small {
      padding: 2px var(--space-2);
      font-size: var(--text-sm);
    }
    .grid-table {
      max-width: none;
    }
    .mono {
      padding: var(--space-2);
      font-family: var(--font-mono);
      font-size: var(--text-sm);
    }
    .value,
    .by {
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
    }
    .col-by {
      width: 30%;
    }
    .by {
      padding: var(--space-2);
      font-size: var(--text-sm);
      color: var(--color-text-muted);
    }
    .none {
      margin: var(--space-2) 0;
      text-align: left;
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class RuntimeVars {
  private readonly store = inject(WorkspaceStore);
  private readonly transloco = inject(TranslocoService);
  /** The environment (0: none). */
  readonly envId = input(0);
  protected readonly vars = signal<RuntimeVarRow[]>([]);

  constructor() {
    effect(() => {
      const ws = this.store.currentId();
      const env = this.envId();
      untracked(() => void this.load(ws, env));
    });
    const off = Events.On('runtimeVars.changed', (e) => {
      if (e.data === this.store.currentId()) {
        void this.load(e.data, this.envId());
      }
    });
    inject(DestroyRef).onDestroy(off);
  }

  private async load(ws: number, env: number): Promise<void> {
    if (!ws) {
      this.vars.set([]);
      return;
    }
    try {
      this.vars.set((await WorkspaceService.GetRuntimeVars(ws, env)) ?? []);
    } catch {
      this.vars.set([]);
    }
  }

  /** "2 min ago", in the app's language. */
  protected ago(ms: number): string {
    return relativeTime(ms, Date.now(), this.transloco.getActiveLang());
  }

  protected remove(key: string): void {
    const ws = this.store.currentId();
    const env = this.envId();
    void this.store.run(() => WorkspaceService.DeleteRuntimeVar(ws, env, key));
  }

  protected clear(): void {
    const ws = this.store.currentId();
    const env = this.envId();
    void this.store.run(() => WorkspaceService.ClearRuntimeVars(ws, env));
  }
}

/** How long ago `ms` was, from `now`: "just now", "2 min ago", "yesterday"… */
export function relativeTime(ms: number, now: number, lang: string): string {
  const format = new Intl.RelativeTimeFormat(lang, { numeric: 'auto', style: 'short' });
  const seconds = Math.round((ms - now) / 1000);
  const units: [Intl.RelativeTimeFormatUnit, number][] = [
    ['day', 86400],
    ['hour', 3600],
    ['minute', 60],
  ];
  for (const [unit, size] of units) {
    if (Math.abs(seconds) >= size) {
      return format.format(Math.round(seconds / size), unit);
    }
  }
  return format.format(0, 'second');
}
