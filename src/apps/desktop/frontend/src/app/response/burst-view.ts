import { ChangeDetectionStrategy, Component, computed, inject, input, output } from '@angular/core';
import { TranslocoDirective, TranslocoService } from '@jsverse/transloco';
import { BurstProgress, BurstView as Burst } from '@bindings/apps/desktop';

import { errorKey } from '../core/error-key';
import { formatBytes, formatDuration } from '../core/format';

/** s2 for 2xx, s4 for 4xx… (as the response panel). */
export function statusClass(status: number): string {
  return status >= 500
    ? 's5'
    : status >= 400
      ? 's4'
      : status >= 300
        ? 's3'
        : status >= 200
          ? 's2'
          : 's1';
}

/**
 * A burst: while it runs, how far it is; then the statuses, the durations
 * and every send, each opening its response.
 */
@Component({
  selector: 'app-burst-view',
  imports: [TranslocoDirective],
  template: `
    <ng-container *transloco="let t">
      @if (progress(); as p) {
        <div class="running" role="status">
          <div
            class="bar"
            role="progressbar"
            aria-valuemin="0"
            [attr.aria-valuemax]="p.total"
            [attr.aria-valuenow]="p.done"
          >
            <span [style.width.%]="(p.done / p.total) * 100"></span>
          </div>
          <span>{{ t('burst.progress', { done: p.done, total: p.total }) }}</span>
        </div>
      } @else if (burst(); as b) {
        <p class="headline">
          {{
            t('burst.headline', {
              count: b.runs?.length ?? 0,
              concurrency: b.concurrency,
              time: duration(b.totalMs),
            })
          }}
          @if (b.perSecond) {
            · {{ t('burst.perSecond', { rate: rate(b.perSecond) }) }}
          }
          @if (b.cancelled) {
            <span class="pill muted">{{ t('burst.cancelled', { count: b.count }) }}</span>
          }
        </p>
        <div class="counts">
          @for (c of b.counts; track $index) {
            @if (c.error) {
              <span class="status s5" [attr.title]="t(errorKey(c.error))"
                >{{ c.error }} <small>×{{ c.count }}</small></span
              >
            } @else {
              <span [class]="'status ' + cls(c.status)"
                >{{ c.status }} <small>×{{ c.count }}</small></span
              >
            }
          }
        </div>
        @if (b.maxMs) {
          <dl class="stats">
            @for (s of stats(); track s.key) {
              <div>
                <dt>{{ t('burst.stats.' + s.key) }}</dt>
                <dd>{{ duration(s.ms) }}</dd>
              </div>
            }
          </dl>
        }
        <div class="runs">
          <table class="grid-table">
            <thead>
              <tr>
                <th class="num">#</th>
                <th>{{ t('burst.start') }}</th>
                <th>{{ t('burst.status') }}</th>
                <th class="num">{{ t('response.duration') }}</th>
                <th class="num">{{ t('response.size') }}</th>
              </tr>
            </thead>
            <tbody>
              @for (r of b.runs; track r.index) {
                <tr
                  role="button"
                  tabindex="0"
                  [attr.aria-label]="t('burst.open', { n: r.index + 1 })"
                  (click)="opened.emit(r.index)"
                  (keydown.enter)="opened.emit(r.index)"
                >
                  <td class="num">{{ r.index + 1 }}</td>
                  <td class="mono">+{{ duration(r.startMs) }}</td>
                  <td>
                    @if (r.error) {
                      <span class="status s5">{{ t(errorKey(r.error)) }}</span>
                    } @else {
                      <span [class]="'status ' + cls(r.status)">{{ r.status }}</span>
                    }
                  </td>
                  <td class="num mono">{{ duration(r.durationMs) }}</td>
                  <td class="num mono">{{ r.error ? '' : bytes(r.size) }}</td>
                </tr>
              }
            </tbody>
          </table>
        </div>
      }
    </ng-container>
  `,
  styles: `
    :host {
      display: flex;
      flex-direction: column;
      gap: var(--space-3);
      min-height: 0;
      flex: 1;
    }
    .running {
      display: flex;
      align-items: center;
      gap: var(--space-3);
      padding: var(--space-4) 0;
      color: var(--color-text-muted);
    }
    .bar {
      flex: 1;
      max-width: 360px;
      height: 6px;
      border-radius: 3px;
      background: var(--color-border);
      overflow: hidden;

      span {
        display: block;
        height: 100%;
        background: var(--color-accent);
        transition: width 0.1s linear;
      }
    }
    .headline {
      margin: 0;
      display: flex;
      align-items: center;
      flex-wrap: wrap;
      gap: var(--space-2);
    }
    .counts {
      display: flex;
      flex-wrap: wrap;
      gap: var(--space-2);
    }
    .status {
      padding: 1px var(--space-2);
      border-radius: var(--radius);
      font-family: var(--font-mono);
      font-weight: 600;
      white-space: nowrap;

      small {
        font-weight: 400;
        opacity: 0.8;
      }
      &.s1 {
        color: var(--color-text-muted);
      }
      &.s2 {
        background: color-mix(in srgb, var(--color-success) 18%, transparent);
        color: var(--color-success);
      }
      &.s3 {
        background: color-mix(in srgb, var(--method-put) 18%, transparent);
        color: var(--method-put);
      }
      &.s4 {
        background: color-mix(in srgb, var(--color-warning) 18%, transparent);
        color: var(--color-warning);
      }
      &.s5 {
        background: color-mix(in srgb, var(--color-danger) 18%, transparent);
        color: var(--color-danger);
      }
    }
    .stats {
      display: flex;
      flex-wrap: wrap;
      gap: var(--space-6);
      margin: 0;

      dt {
        font-size: var(--text-sm);
        color: var(--color-text-muted);
      }
      dd {
        margin: 0;
        font-family: var(--font-mono);
        font-weight: 600;
      }
    }
    .runs {
      flex: 1;
      min-height: 0;
      overflow-y: auto;
    }
    .num {
      text-align: right;
    }
    .mono {
      font-family: var(--font-mono);
    }
    tbody tr {
      cursor: pointer;

      &:hover,
      &:focus-visible {
        background: var(--color-hover);
        outline: none;
      }
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class BurstView {
  readonly burst = input<Burst | null>(null);
  readonly progress = input<BurstProgress | null>(null);
  /** A run was clicked: its index. */
  readonly opened = output<number>();
  private readonly transloco = inject(TranslocoService);

  protected readonly stats = computed(() => {
    const b = this.burst();
    return b
      ? [
          { key: 'min', ms: b.minMs },
          { key: 'median', ms: b.medianMs },
          { key: 'p95', ms: b.p95Ms },
          { key: 'max', ms: b.maxMs },
          { key: 'avg', ms: b.avgMs },
        ]
      : [];
  });

  protected cls = statusClass;

  protected duration(ms: number): string {
    return formatDuration(ms, this.transloco.getActiveLang());
  }

  protected bytes(n: number): string {
    return formatBytes(n, this.transloco.getActiveLang());
  }

  protected rate(n: number): string {
    return new Intl.NumberFormat(this.transloco.getActiveLang(), {
      maximumFractionDigits: 1,
    }).format(n);
  }

  protected errorKey(code: string): string {
    return errorKey(this.transloco, code);
  }
}
