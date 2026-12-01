import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { TranslocoDirective, TranslocoService } from '@jsverse/transloco';
import { FolderDraft, HeaderRow, VarRow } from '@bindings/apps/desktop';

import { errorKey } from '../core/error-key';
import { PreviewStore } from '../core/preview.store';
import { FolderTab, TabsStore, isDirty, tabKey } from '../core/tabs.store';
import { WorkspaceStore } from '../core/workspace.store';
import { MergedHeaders } from './merged-headers';
import { MergedVars } from './merged-vars';

/** The folder editor: the variables and headers its requests inherit. */
@Component({
  selector: 'app-folder-editor',
  imports: [TranslocoDirective, MergedHeaders, MergedVars],
  template: `
    <ng-container *transloco="let t">
      <div class="page">
        <div class="page-head">
          <div class="page-title">
            <p class="crumbs">{{ crumbs().join(' › ') }}</p>
            <h1>
              <svg class="folder-icon" viewBox="0 0 12 12" aria-hidden="true">
                <path d="M1 3.5V10h10V4.5H5.5l-1-1.5H1z" />
              </svg>
              <span class="title-name">{{ tab().name }}</span>
            </h1>
            @if (tab().scope; as s) {
              <p class="applies">
                {{ t('editor.appliesTo', { requests: s.requests, folders: s.folders }) }}
              </p>
            }
          </div>
          @if (dirty()) {
            <span class="unsaved">{{ t('common.unsaved') }}</span>
          }
          <button type="button" class="btn" [disabled]="!dirty()" (click)="tabs.revert(key())">
            {{ t('common.cancel') }}
          </button>
          <button
            type="button"
            class="btn primary"
            [disabled]="!dirty()"
            [attr.title]="t('editor.saveShortcut')"
            (click)="save()"
          >
            {{ t('common.save') }}
          </button>
        </div>
        @if (tab().error; as err) {
          <div class="alert" role="alert">{{ t(errorKey(err.code), err.params ?? {}) }}</div>
        }

        <section class="card">
          <div class="card-head">
            <h2>{{ t('editor.variables') }}</h2>
          </div>
          <app-merged-vars
            level="folder"
            [rows]="tab().draft.vars ?? []"
            [preview]="preview()"
            (rowsChange)="setVars($event)"
          />
        </section>
        <section class="card">
          <div class="card-head">
            <h2>{{ t('editor.headers') }}</h2>
          </div>
          <app-merged-headers
            level="folder"
            [rows]="tab().draft.headers ?? []"
            [preview]="preview()"
            (rowsChange)="setHeaders($event)"
          />
        </section>
      </div>
    </ng-container>
  `,
  styles: `
    :host {
      display: block;
      flex: 1;
      min-height: 0;
      overflow-y: auto;
    }
    .folder-icon {
      width: 20px;
      height: 20px;
      flex: none;
      fill: none;
      stroke: var(--color-warning);
      stroke-width: 1;
    }
    .title-name {
      overflow: hidden;
      text-overflow: ellipsis;
    }
    .applies {
      margin: 0;
      color: var(--color-text-muted);
    }
    .unsaved {
      align-self: center;
      font-size: var(--text-sm);
      color: var(--color-warning);
    }
    .page-head > .btn {
      align-self: center;
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class FolderEditor {
  readonly tab = input.required<FolderTab>();
  protected readonly tabs = inject(TabsStore);
  private readonly previews = inject(PreviewStore);
  private readonly transloco = inject(TranslocoService);

  protected readonly key = computed(() => tabKey(this.tab()));
  protected readonly dirty = computed(() => isDirty(this.tab()));
  private readonly workspaces = inject(WorkspaceStore);
  /** Where the folder sits: the workspace, then its parents. */
  protected readonly crumbs = computed(() => [
    this.workspaces.view()?.name ?? '',
    ...this.tab().path.slice(0, -1),
  ]);
  protected readonly preview = computed(() => this.previews.of(this.tab()));

  protected setVars(vars: VarRow[]): void {
    this.tabs.edit<FolderDraft>(this.key(), (d) => ({ ...d, vars }));
  }

  protected setHeaders(headers: HeaderRow[]): void {
    this.tabs.edit<FolderDraft>(this.key(), (d) => ({ ...d, headers }));
  }

  protected save(): void {
    void this.tabs.save(this.key());
  }

  protected errorKey(code: string): string {
    return errorKey(this.transloco, code);
  }
}
