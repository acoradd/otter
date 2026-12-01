import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  afterNextRender,
  input,
  output,
  viewChild,
} from '@angular/core';
import { TranslocoDirective } from '@jsverse/transloco';

/** A row the bulk editor writes: headers and variables of a level. */
export interface BulkRow {
  key: string;
  value: string;
  enabled: boolean;
}

/** One row per line, "key: value"; a disabled row starts with "//". */
export function toBulk(rows: BulkRow[]): string {
  return rows
    .filter((r) => r.key || r.value)
    .map((r) => `${r.enabled ? '' : '// '}${r.key}: ${r.value}`)
    .join('\n');
}

/**
 * Reads the bulk text back: blank lines are skipped, the value is what
 * follows the first ":" (a line without one is a key with no value).
 */
export function fromBulk(text: string): BulkRow[] {
  const rows: BulkRow[] = [];
  for (const raw of text.split(/\r?\n/)) {
    let line = raw.trim();
    if (!line) {
      continue;
    }
    let enabled = true;
    if (line.startsWith('//')) {
      enabled = false;
      line = line.slice(2).trim();
    }
    const colon = line.indexOf(':');
    const key = (colon < 0 ? line : line.slice(0, colon)).trim();
    const value = colon < 0 ? '' : line.slice(colon + 1).trim();
    if (key || value) {
      rows.push({ key, value, enabled });
    }
  }
  return rows;
}

/** The rows of a level as text, one per line (like Postman's bulk edit). */
@Component({
  selector: 'app-bulk-editor',
  imports: [TranslocoDirective],
  template: `
    <ng-container *transloco="let t">
      <textarea
        #area
        class="input mono bulk"
        spellcheck="false"
        [attr.aria-label]="label()"
        [placeholder]="placeholder()"
        [value]="initial"
        (input)="rowsChange.emit(parse($any($event.target).value))"
      ></textarea>
      <p class="hint">{{ t('editor.bulkHint') }}</p>
    </ng-container>
  `,
  styles: `
    :host {
      display: flex;
      flex-direction: column;
      gap: var(--space-1);
    }
    .bulk {
      min-height: 180px;
      height: auto;
      padding: var(--space-2);
      line-height: 1.6;
      resize: vertical;
    }
    .hint {
      margin: 0;
      font-size: var(--text-sm);
      color: var(--color-text-muted);
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class BulkEditor {
  readonly rows = input.required<BulkRow[]>();
  readonly label = input('');
  readonly placeholder = input('');
  readonly rowsChange = output<BulkRow[]>();
  protected readonly parse = fromBulk;
  /** The text when the editor opened: typing must not be rewritten under the caret. */
  protected initial = '';
  private readonly area = viewChild.required<ElementRef<HTMLTextAreaElement>>('area');

  constructor() {
    afterNextRender(() => this.area().nativeElement.focus());
  }

  ngOnInit(): void {
    this.initial = toBulk(this.rows());
  }
}
