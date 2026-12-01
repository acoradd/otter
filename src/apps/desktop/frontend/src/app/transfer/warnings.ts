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
        <ul class="notes" [attr.aria-label]="t('transfer.warningsTitle')">
          @for (w of list(); track $index) {
            <li class="warn">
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
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TransferWarnings {
  readonly warnings = input.required<Warning[] | null>();
  protected readonly list = computed(() => this.warnings() ?? []);
}
