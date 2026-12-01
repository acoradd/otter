import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  output,
  signal,
} from '@angular/core';
import { TranslocoDirective } from '@jsverse/transloco';

import { WorkspaceStore } from '../core/workspace.store';
import { envTone } from './env-tone';

/** The top bar's environment button and its menu: pick the active one, or manage them. */
@Component({
  selector: 'app-environment-picker',
  imports: [TranslocoDirective],
  templateUrl: './environment-picker.html',
  styleUrl: './picker.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '(document:keydown.escape)': 'menuAt.set(null)' },
})
export class EnvironmentPicker {
  protected readonly store = inject(WorkspaceStore);
  readonly manageEnvironments = output<void>();

  protected readonly menuAt = signal<{ x: number; y: number } | null>(null);
  protected readonly tone = envTone;
  protected readonly activeName = computed(() => {
    const v = this.store.view();
    return v?.environments?.find((e) => e.id === v.activeEnvironmentId)?.name ?? '';
  });

  protected toggle(event: MouseEvent): void {
    if (this.menuAt()) {
      this.menuAt.set(null);
      return;
    }
    const r = (event.currentTarget as HTMLElement).getBoundingClientRect();
    this.menuAt.set({ x: r.left, y: r.bottom + 4 });
  }

  protected async choose(id: number): Promise<void> {
    this.menuAt.set(null);
    await this.store.setActiveEnvironment(id);
  }

  protected manage(): void {
    this.menuAt.set(null);
    this.manageEnvironments.emit();
  }
}
