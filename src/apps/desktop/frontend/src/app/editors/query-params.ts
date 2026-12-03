import { ChangeDetectionStrategy, Component, computed, input, output, signal } from '@angular/core';
import { TranslocoDirective } from '@jsverse/transloco';
import { ParamRow } from '@bindings/apps/desktop';

import { VarMap } from '../core/preview.store';
import { VarInput } from '../shared/var-input';
import { BulkEditor, BulkRow } from './bulk';
import { QueryParam, paramsOf, withParams } from './params';

/**
 * The query parameters of a request, in step with its URL (like Postman's
 * Params tab): editing a row rewrites the URL's query, editing the URL
 * rewrites the rows. An unchecked parameter leaves the URL and is not sent;
 * it stays here, at its place.
 */
@Component({
  selector: 'app-query-params',
  imports: [TranslocoDirective, VarInput, BulkEditor],
  template: `
    <ng-container *transloco="let t">
      @if (bulk()) {
        <app-bulk-editor
          [rows]="rows()"
          [label]="t('editor.params')"
          placeholder="page: 1"
          (rowsChange)="setBulk($event)"
        />
      } @else {
        <table class="grid-table">
          <thead>
            <tr>
              <th class="col-check">
                <span class="sr-only">{{ t('editor.enabled') }}</span>
              </th>
              <th>{{ t('editor.paramName') }}</th>
              <th>{{ t('editor.value') }}</th>
              <th class="col-actions">
                <span class="sr-only">{{ t('common.actions') }}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            @for (row of rows(); track $index) {
              <tr [class.disabled]="!row.enabled">
                <td class="col-check">
                  <input
                    type="checkbox"
                    [checked]="row.enabled"
                    [attr.aria-label]="t('editor.enabled')"
                    (change)="set($index, { enabled: $any($event.target).checked })"
                  />
                </td>
                <td>
                  <app-var-input
                    [class.inherited-value]="!row.enabled"
                    [value]="row.key"
                    [vars]="vars()"
                    [label]="t('editor.paramName')"
                    (valueChange)="set($index, { key: $event })"
                  />
                </td>
                <td>
                  <app-var-input
                    [class.inherited-value]="!row.enabled"
                    [value]="row.value"
                    [vars]="vars()"
                    [label]="t('editor.value')"
                    (valueChange)="set($index, { value: $event })"
                  />
                </td>
                <td class="col-actions">
                  <button
                    type="button"
                    class="icon-btn"
                    [attr.aria-label]="t('editor.removeRow')"
                    [attr.title]="t('editor.removeRow')"
                    (click)="remove($index)"
                  >
                    <svg viewBox="0 0 12 12" aria-hidden="true">
                      <path d="M2 2l8 8M10 2l-8 8" />
                    </svg>
                  </button>
                </td>
              </tr>
            } @empty {
              <tr>
                <td colspan="4" class="empty">{{ t('editor.noParams') }}</td>
              </tr>
            }
          </tbody>
        </table>
      }
      <div class="foot">
        @if (!bulk()) {
          <button type="button" class="btn add" (click)="add()">
            + {{ t('editor.addParam') }}
          </button>
        }
        <span class="hint">{{ t('editor.paramsHint') }}</span>
        <button type="button" class="btn small link-btn" (click)="bulk.set(!bulk())">
          {{ t(bulk() ? 'editor.tableEdit' : 'editor.bulkEdit') }}
        </button>
      </div>
    </ng-container>
  `,
  styles: `
    :host {
      display: flex;
      flex-direction: column;
      gap: var(--space-2);
    }
    .foot {
      display: flex;
      align-items: center;
      gap: var(--space-2);
    }
    .link-btn {
      border-color: transparent;
      background: transparent;
      color: var(--color-accent);
    }
    .hint {
      flex: 1;
      font-size: var(--text-sm);
      color: var(--color-text-muted);
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class QueryParams {
  readonly url = input.required<string>();
  readonly disabled = input.required<ParamRow[] | null>();
  readonly vars = input<VarMap>(new Map());
  /** The new URL and the parameters turned off, together. */
  readonly changed = output<{ url: string; disabledParams: ParamRow[] }>();
  readonly bulk = signal(false);

  protected readonly rows = computed(() => paramsOf(this.url(), this.disabled()));

  private emit(rows: QueryParam[]): void {
    this.changed.emit(withParams(this.url(), rows));
  }

  protected set(index: number, change: Partial<QueryParam>): void {
    this.emit(this.rows().map((r, i) => (i === index ? { ...r, ...change } : r)));
  }

  protected remove(index: number): void {
    this.emit(this.rows().filter((_, i) => i !== index));
  }

  protected add(): void {
    this.emit([...this.rows(), { key: '', value: '', enabled: true }]);
  }

  protected setBulk(rows: BulkRow[]): void {
    this.emit(rows.map((r) => ({ ...r, equals: true })));
  }
}
