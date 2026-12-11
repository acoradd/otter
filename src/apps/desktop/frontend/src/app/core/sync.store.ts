import { DestroyRef, Injectable, computed, effect, inject, signal, untracked } from '@angular/core';
import { Events } from '@wailsio/runtime';
import { SyncFolderChoice, SyncService, SyncStatus } from '@bindings/apps/desktop';

import { BackendError, backendError } from './backend-error';
import { WorkspaceStore } from './workspace.store';

/** What came from the disk in the last sync, shown for a moment. */
export interface SyncNotice {
  workspaceId: number;
  added: number;
  updated: number;
  moved: number;
  deleted: number;
}

/**
 * The synced folder of the open workspace (docs/adr/0008-synced-folder.md):
 * its status as Go reports it, and the commands to link, unlink and open
 * one. Go does the syncing; the frontend only shows it.
 */
@Injectable({ providedIn: 'root' })
export class SyncStore {
  private readonly workspaces = inject(WorkspaceStore);
  private readonly statuses = signal<ReadonlyMap<number, SyncStatus>>(new Map());
  readonly current = computed(() => this.statuses().get(this.workspaces.currentId()) ?? null);
  readonly notice = signal<SyncNotice | null>(null);
  readonly error = signal<BackendError | null>(null);
  readonly busy = signal(false);
  private noticeTimer: ReturnType<typeof setTimeout> | undefined;

  constructor() {
    const off = Events.On('sync.status', (e) => this.take(e.data as SyncStatus));
    inject(DestroyRef).onDestroy(() => {
      off();
      clearTimeout(this.noticeTimer);
    });
    effect(() => {
      const ws = this.workspaces.currentId();
      untracked(() => void this.load(ws));
    });
  }

  private async load(ws: number): Promise<void> {
    if (!ws) {
      return;
    }
    try {
      this.set(await SyncService.GetSyncStatus(ws));
    } catch {
      // No status: shown as not synced.
    }
  }

  private set(st: SyncStatus): void {
    this.statuses.update((m) => new Map(m).set(st.workspaceId, st));
  }

  private take(st: SyncStatus): void {
    this.set(st);
    if (st.added + st.updated + st.moved + st.deleted > 0) {
      this.notice.set({
        workspaceId: st.workspaceId,
        added: st.added,
        updated: st.updated,
        moved: st.moved,
        deleted: st.deleted,
      });
      clearTimeout(this.noticeTimer);
      this.noticeTimer = setTimeout(() => this.notice.set(null), 10_000);
    }
  }

  /** Asks for a folder; null when cancelled or it failed (error set). */
  async choose(): Promise<SyncFolderChoice | null> {
    this.error.set(null);
    try {
      const c = await SyncService.ChooseSyncFolder();
      return c.path ? c : null;
    } catch (err) {
      this.error.set(backendError(err));
      return null;
    }
  }

  link(path: string): Promise<boolean> {
    const ws = this.workspaces.currentId();
    return this.run(async () => this.set(await SyncService.LinkFolder(ws, path)));
  }

  unlink(): Promise<boolean> {
    const ws = this.workspaces.currentId();
    return this.run(() => SyncService.UnlinkFolder(ws));
  }

  syncNow(): Promise<boolean> {
    const ws = this.workspaces.currentId();
    return this.run(async () => this.set(await SyncService.Sync(ws)));
  }

  /**
   * Opens a folder holding a collection as a new workspace, and shows it.
   * A failure shows where workspace errors do.
   */
  async openFolder(): Promise<boolean> {
    const ok = await this.run(async () => {
      const ws = await SyncService.OpenFolder();
      if (ws) {
        await this.workspaces.open(ws);
      }
    });
    if (!ok) {
      this.workspaces.error.set(this.error());
    }
    return ok;
  }

  private async run(call: () => Promise<unknown>): Promise<boolean> {
    this.busy.set(true);
    this.error.set(null);
    try {
      await call();
      return true;
    } catch (err) {
      this.error.set(backendError(err));
      return false;
    } finally {
      this.busy.set(false);
    }
  }
}
