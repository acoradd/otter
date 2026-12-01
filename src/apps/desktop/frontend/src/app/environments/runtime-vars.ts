import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { TranslocoDirective } from '@jsverse/transloco';
import { Events } from '@wailsio/runtime';
import { RuntimeVarRow, WorkspaceService } from '@bindings/apps/desktop';

import { WorkspaceStore } from '../core/workspace.store';

/**
 * The runtime variables of the open workspace, for its active environment:
 * set by post-request scripts, they win over every other definition.
 */
@Component({
  selector: 'app-runtime-vars',
  imports: [TranslocoDirective],
  template: `
    <ng-container *transloco="let t">
      <p class="hint">
        {{ t('runtime.hint', { env: environment() || t('sidebar.noEnvironment') }) }}
      </p>
      @if (vars().length) {
        <table class="grid-table">
          <thead>
            <tr>
              <th>{{ t('editor.varName') }}</th>
              <th>{{ t('editor.value') }}</th>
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
        <button type="button" class="btn danger" (click)="clear()">{{ t('runtime.clear') }}</button>
      } @else {
        <p class="empty">{{ t('runtime.none') }}</p>
      }
    </ng-container>
  `,
  styles: `
    :host {
      display: flex;
      flex-direction: column;
      align-items: flex-start;
      gap: var(--space-3);
    }
    .hint {
      margin: 0;
      color: var(--color-text-muted);
      font-size: var(--text-sm);
    }
    .mono {
      padding: var(--space-1) var(--space-2);
      font-family: var(--font-mono);
      font-size: var(--text-sm);
    }
    .value {
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class RuntimeVars {
  private readonly store = inject(WorkspaceStore);
  protected readonly vars = signal<RuntimeVarRow[]>([]);
  protected readonly environment = computed(() => {
    const view = this.store.view();
    return view?.environments?.find((e) => e.id === view.activeEnvironmentId)?.name ?? '';
  });

  constructor() {
    effect(() => {
      const ws = this.store.currentId();
      this.store.view(); // the active environment
      untracked(() => void this.load(ws));
    });
    const off = Events.On('runtimeVars.changed', (e) => {
      if (e.data === this.store.currentId()) {
        void this.load(e.data);
      }
    });
    inject(DestroyRef).onDestroy(off);
  }

  private async load(ws: number): Promise<void> {
    if (!ws) {
      this.vars.set([]);
      return;
    }
    try {
      this.vars.set((await WorkspaceService.GetRuntimeVars(ws)) ?? []);
    } catch {
      this.vars.set([]);
    }
  }

  protected remove(key: string): void {
    const ws = this.store.currentId();
    void this.store.run(() => WorkspaceService.DeleteRuntimeVar(ws, key));
  }

  protected clear(): void {
    const ws = this.store.currentId();
    void this.store.run(() => WorkspaceService.ClearRuntimeVars(ws));
  }
}
