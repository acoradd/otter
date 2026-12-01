import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { TranslocoDirective } from '@jsverse/transloco';
import { Warning } from '@bindings/internal/importexport';

/** What an import or an export converted with a loss. */
@Component({
  selector: 'app-transfer-warnings',
  imports: [TranslocoDirective],
  template: `
    @if (list().length) {
      <ng-container *transloco="let t">
        <p class="label">{{ t('transfer.warningsTitle') }}</p>
        <ul class="warnings">
          @for (w of list(); track $index) {
            <li>
              {{ t('transfer.warnings.' + w.code, w.params ?? {}) }}
              @if (w.count > 1) {
                <span class="pill muted">{{ t('transfer.times', { count: w.count }) }}</span>
              }
            </li>
          }
        </ul>
      </ng-container>
    }
  `,
  styles: `
    .label {
      margin: var(--space-2) 0 var(--space-1);
      font-size: var(--text-xs);
      color: var(--color-text-muted);
    }
    .warnings {
      margin: 0;
      padding-left: var(--space-4);
      color: var(--color-warning, inherit);
    }
    li + li {
      margin-top: var(--space-1);
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TransferWarnings {
  readonly warnings = input.required<Warning[] | null>();
  protected readonly list = computed(() => this.warnings() ?? []);
}
