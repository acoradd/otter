import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import { TranslocoDirective, TranslocoService } from '@jsverse/transloco';
import { Events } from '@wailsio/runtime';
import { SecretsService } from '@bindings/apps/desktop';
import { EnvVarRow, EnvironmentView, WorkspaceService } from '@bindings/apps/desktop';

import { backendError } from '../core/backend-error';
import { errorKey } from '../core/error-key';
import { WorkspaceStore } from '../core/workspace.store';
import { NameForm } from '../shared/name-form';
import { WorkspaceSettingsPanel } from '../workspace-settings/workspace-settings';
import { SyncSettings } from '../workspace-settings/sync-settings';
import { RuntimeVars } from './runtime-vars';

/** A variable being edited, with a stable identity for the list. */
interface Row extends EnvVarRow {
  uid: number;
}

type Mode = 'idle' | 'create' | 'rename' | 'delete';
/** What the screen shows: an environment, or a workspace setting. */
export type EnvSection = 'env' | 'network' | 'cookies' | 'sync';

/** The colours of an environment's dot (store.EnvColors). */
export const ENV_COLORS = [
  'gray',
  'green',
  'teal',
  'blue',
  'violet',
  'pink',
  'red',
  'orange',
  'yellow',
];

let nextUid = 1;
const toRows = (vars: EnvVarRow[] | null | undefined): Row[] =>
  (vars ?? []).map((v) => ({ ...v, uid: nextUid++ }));
const toVars = (rows: Row[]): EnvVarRow[] =>
  rows.map(({ key, value, secret, enabled, locked }) => ({ key, value, secret, enabled, locked }));

/**
 * The environments and settings of the open workspace, in place of the
 * collection: a column listing the environments and the workspace's
 * settings, then the variables of the selected environment (key, value,
 * secret, enabled, saved together) and its runtime variables.
 */
@Component({
  selector: 'app-environments',
  imports: [TranslocoDirective, NameForm, RuntimeVars, WorkspaceSettingsPanel, SyncSettings],
  templateUrl: './environments.html',
  styleUrl: './environments.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '(document:keydown.escape)': 'menuAt.set(null)' },
})
export class Environments {
  /** The section shown first. */
  readonly initial = input<EnvSection>('env');
  protected readonly section = signal<EnvSection>('env');
  protected readonly colors = ENV_COLORS;
  protected readonly menuAt = signal<{
    kind: 'colors' | 'more';
    x: number;
    right: number;
    y: number;
  } | null>(null);
  protected readonly store = inject(WorkspaceStore);
  private readonly transloco = inject(TranslocoService);
  readonly closed = output<void>();

  protected readonly environments = computed(() => this.store.view()?.environments ?? []);
  private readonly chosen = signal(0);
  /** The selected environment: the one chosen if it still exists, else the active one, else the first. */
  protected readonly selectedId = computed(() => {
    const list = this.environments();
    const active = this.store.view()?.activeEnvironmentId ?? 0;
    for (const id of [this.chosen(), active]) {
      if (list.some((e) => e.id === id)) {
        return id;
      }
    }
    return list[0]?.id ?? 0;
  });

  /** The selected environment as the workspace lists it (its colour). */
  protected readonly item = computed(
    () => this.environments().find((e) => e.id === this.selectedId()) ?? null,
  );
  protected readonly env = signal<EnvironmentView | null>(null);
  protected readonly rows = signal<Row[]>([]);
  protected readonly dirty = computed(() => {
    const saved = this.env()?.vars ?? [];
    return JSON.stringify(toVars(this.rows())) !== JSON.stringify(saved);
  });
  protected readonly revealed = signal<ReadonlySet<number>>(new Set());
  protected readonly hasSecrets = computed(() => this.rows().some((r) => r.secret));
  protected readonly mode = signal<Mode>('idle');
  /** The OS keyring can hold the key of secrets: without it, they cannot be saved. */
  protected readonly keyring = signal(true);
  protected readonly saveError = signal<{ code: string; params?: Record<string, unknown> } | null>(
    null,
  );

  constructor() {
    effect(() => {
      const initial = this.initial();
      untracked(() => this.section.set(initial));
    });
    void SecretsService.GetSecretsStatus().then(
      (s) => this.keyring.set(s.available),
      () => undefined,
    );
    effect(() => {
      const id = this.selectedId();
      untracked(() => void this.load(id));
    });
    const off = Events.On('environment.changed', (event) => {
      if (event.data === this.store.currentId() && !this.dirty()) {
        void this.load(this.selectedId());
      }
    });
    inject(DestroyRef).onDestroy(off);
  }

  private async load(id: number): Promise<void> {
    if (!id) {
      this.env.set(null);
      this.rows.set([]);
      return;
    }
    try {
      const view = await WorkspaceService.GetEnvironmentView(id);
      this.env.set(view);
      this.rows.set(toRows(view.vars));
      this.revealed.set(new Set());
      this.saveError.set(null);
    } catch (err) {
      this.store.error.set(backendError(err));
    }
  }

  protected select(id: number): void {
    this.chosen.set(id);
    this.section.set('env');
    this.mode.set('idle');
  }

  protected show(section: EnvSection): void {
    this.section.set(section);
    this.mode.set('idle');
  }

  protected openColors(event: MouseEvent): void {
    const r = (event.currentTarget as HTMLElement).getBoundingClientRect();
    this.menuAt.set({ kind: 'colors', x: r.left, right: 0, y: r.bottom + 4 });
  }

  protected openMenu(event: MouseEvent): void {
    const r = (event.currentTarget as HTMLElement).getBoundingClientRect();
    this.menuAt.set({ kind: 'more', x: 0, right: window.innerWidth - r.right, y: r.bottom + 4 });
  }

  protected menuMode(mode: Mode): void {
    this.menuAt.set(null);
    this.mode.set(mode);
  }

  protected async setColor(color: string): Promise<void> {
    this.menuAt.set(null);
    const id = this.selectedId();
    await this.store.run(() => WorkspaceService.SetEnvironmentColor(id, color));
  }

  protected async duplicate(): Promise<void> {
    const id = this.selectedId();
    let copy = 0;
    if (
      await this.store.run(async () => (copy = await WorkspaceService.DuplicateEnvironment(id)))
    ) {
      this.chosen.set(copy);
    }
  }

  protected async create(name: string): Promise<void> {
    const workspaceId = this.store.currentId();
    let id = 0;
    if (
      await this.store.run(
        async () => (id = await WorkspaceService.CreateEnvironment(workspaceId, name)),
      )
    ) {
      this.chosen.set(id);
      this.section.set('env');
      this.mode.set('idle');
    }
  }

  protected async rename(name: string): Promise<void> {
    const id = this.selectedId();
    if (await this.store.run(() => WorkspaceService.RenameEnvironment(id, name))) {
      this.mode.set('idle');
    }
  }

  protected async delete(): Promise<void> {
    const id = this.selectedId();
    if (await this.store.run(() => WorkspaceService.DeleteEnvironment(id))) {
      this.mode.set('idle');
    }
  }

  protected addRow(): void {
    this.rows.update((rows) => [
      ...rows,
      { key: '', value: '', secret: false, enabled: true, locked: false, uid: nextUid++ },
    ]);
  }

  protected removeRow(uid: number): void {
    this.rows.update((rows) => rows.filter((r) => r.uid !== uid));
  }

  /** Typing a value unlocks a secret that could not be read: it is entered again. */
  protected editValue(uid: number, value: string): void {
    this.edit(uid, { value, locked: false });
  }

  protected edit(uid: number, change: Partial<EnvVarRow>): void {
    this.rows.update((rows) => rows.map((r) => (r.uid === uid ? { ...r, ...change } : r)));
  }

  protected toggleReveal(uid: number): void {
    this.revealed.update((set) => {
      const next = new Set(set);
      if (!next.delete(uid)) {
        next.add(uid);
      }
      return next;
    });
  }

  protected async save(): Promise<void> {
    const id = this.selectedId();
    try {
      await WorkspaceService.SaveEnvironmentVars(id, toVars(this.rows()));
      this.saveError.set(null);
      await this.load(id);
    } catch (err) {
      this.saveError.set(backendError(err));
    }
  }

  protected revert(): void {
    this.rows.set(toRows(this.env()?.vars));
    this.saveError.set(null);
  }

  protected errorKey(code: string): string {
    return errorKey(this.transloco, code);
  }
}
