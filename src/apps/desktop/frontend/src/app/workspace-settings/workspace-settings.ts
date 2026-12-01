import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  signal,
  untracked,
} from '@angular/core';
import { TranslocoDirective, TranslocoService } from '@jsverse/transloco';
import {
  EditorService,
  SendService,
  WorkspaceService,
  WorkspaceSettings,
} from '@bindings/apps/desktop';
import { Cookie } from '@bindings/internal/httpx';

import { BackendError, backendError } from '../core/backend-error';
import { errorKey } from '../core/error-key';
import { WorkspaceStore } from '../core/workspace.store';

type PathField = 'caCertPath' | 'clientCertPath' | 'clientKeyPath';

/**
 * The network settings of the open workspace: proxy, TLS, certificates,
 * cookies (docs/specs, section 7), and the cookies received so far.
 */
@Component({
  selector: 'app-workspace-settings',
  imports: [TranslocoDirective],
  templateUrl: './workspace-settings.html',
  styleUrl: './workspace-settings.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class WorkspaceSettingsPanel {
  /** The part shown: proxy and certificates, or cookies. */
  readonly part = input<'network' | 'cookies'>('network');
  protected readonly store = inject(WorkspaceStore);
  private readonly transloco = inject(TranslocoService);

  private readonly saved = signal<WorkspaceSettings | null>(null);
  protected readonly draft = signal<WorkspaceSettings | null>(null);
  protected readonly dirty = computed(
    () => JSON.stringify(this.draft()) !== JSON.stringify(this.saved()),
  );
  protected readonly error = signal<BackendError | null>(null);
  protected readonly cookies = signal<Cookie[]>([]);
  protected readonly pathFields: PathField[] = ['caCertPath', 'clientCertPath', 'clientKeyPath'];

  constructor() {
    effect(() => {
      const ws = this.store.currentId();
      untracked(() => void this.load(ws));
    });
  }

  private async load(ws: number): Promise<void> {
    if (!ws) {
      return;
    }
    try {
      const s = await WorkspaceService.GetWorkspaceSettings(ws);
      this.saved.set(s);
      this.draft.set(s);
      this.error.set(null);
    } catch (err) {
      this.error.set(backendError(err));
    }
    await this.loadCookies();
  }

  protected async loadCookies(): Promise<void> {
    this.cookies.set((await SendService.GetCookies(this.store.currentId())) ?? []);
  }

  protected edit(change: Partial<WorkspaceSettings>): void {
    this.draft.update((d) => (d ? { ...d, ...change } : d));
  }

  protected setPath(field: PathField, value: string): void {
    this.draft.update((d) => (d ? { ...d, [field]: value } : d));
  }

  protected async choose(field: PathField): Promise<void> {
    const path = await EditorService.ChooseFile(this.draft()?.[field] ?? '');
    if (path) {
      this.setPath(field, path);
    }
  }

  protected async save(): Promise<void> {
    const draft = this.draft();
    if (!draft) {
      return;
    }
    try {
      await WorkspaceService.SaveWorkspaceSettings(this.store.currentId(), draft);
      this.saved.set(draft);
      this.error.set(null);
    } catch (err) {
      this.error.set(backendError(err));
    }
  }

  protected revert(): void {
    this.draft.set(this.saved());
    this.error.set(null);
  }

  protected async clearCookies(): Promise<void> {
    await SendService.ClearCookies(this.store.currentId());
    await this.loadCookies();
  }

  protected errorKey(code: string): string {
    return errorKey(this.transloco, code);
  }
}
