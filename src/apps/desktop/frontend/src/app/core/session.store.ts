import { DestroyRef, Injectable, effect, inject, untracked } from '@angular/core';
import {
  FolderDraft,
  RequestDraft,
  Session,
  SessionTab,
  WorkspaceService,
} from '@bindings/apps/desktop';

import { TabsStore, isDirty, isNew, tabKey } from './tabs.store';
import { TreeStore } from './tree.store';
import { WorkspaceStore } from './workspace.store';

/** Delay between a change and its save, in ms. */
export const SESSION_DEBOUNCE = 300;

/**
 * Keeps what each workspace shows (open tabs, unsaved changes, the active
 * tab, expanded folders) in Go, and gives it back the first time the
 * workspace opens after a start.
 */
@Injectable({ providedIn: 'root' })
export class SessionStore {
  private readonly workspaces = inject(WorkspaceStore);
  private readonly tabs = inject(TabsStore);
  private readonly tree = inject(TreeStore);

  /** Workspaces given back already (or being given back): saved from then on. */
  private readonly restored = new Map<number, Promise<void>>();
  private timer: ReturnType<typeof setTimeout> | undefined;

  constructor() {
    effect(() => {
      const ws = this.workspaces.currentId();
      if (ws && this.workspaces.view()?.id === ws) {
        untracked(() => void this.restore(ws));
      }
    });
    effect(() => {
      const ws = this.workspaces.currentId();
      const session = this.current();
      untracked(() => this.schedule(ws, session));
    });
    inject(DestroyRef).onDestroy(() => clearTimeout(this.timer));
  }

  /** What the open workspace shows now. */
  private current(): Session {
    return {
      tabs: this.tabs.tabs().map((t): SessionTab => {
        const keep = isNew(t) || isDirty(t);
        return {
          kind: t.kind,
          id: t.id,
          preview: !!t.preview,
          name: isNew(t) ? t.name : '',
          request: keep && t.kind === 'request' ? (t.draft as RequestDraft) : null,
          folder: keep && t.kind === 'folder' ? (t.draft as FolderDraft) : null,
        };
      }),
      active: this.tabs.activeKey(),
      expanded: [...this.tree.expanded()],
    };
  }

  private schedule(ws: number, session: Session): void {
    clearTimeout(this.timer);
    const restoring = this.restored.get(ws);
    if (!ws || !restoring) {
      return;
    }
    this.timer = setTimeout(() => {
      void restoring.then(() => {
        if (ws === this.workspaces.currentId()) {
          void WorkspaceService.SaveSession(ws, this.current()).catch(() => undefined);
        }
      });
    }, SESSION_DEBOUNCE);
  }

  private restore(ws: number): Promise<void> {
    let done = this.restored.get(ws);
    if (!done) {
      done = this.load(ws);
      this.restored.set(ws, done);
    }
    return done;
  }

  private async load(ws: number): Promise<void> {
    let session: Session | null;
    try {
      session = await WorkspaceService.GetSession(ws);
    } catch {
      return;
    }
    if (!session) {
      return;
    }
    if (ws !== this.workspaces.currentId()) {
      this.restored.delete(ws); // left before: given back next time
      return;
    }
    for (const id of session.expanded ?? []) {
      this.tree.setExpanded(id, true);
    }
    const keys = new Map<string, string>();
    for (const t of session.tabs ?? []) {
      const old = tabKey({ kind: t.kind as 'request' | 'folder', id: t.id });
      if (t.id < 0) {
        if (t.request) {
          keys.set(old, this.tabs.restoreNew(t.name ?? '', t.request));
        }
        continue;
      }
      const draft = t.kind === 'request' ? t.request : t.folder;
      const key = await this.tabs.restore(t.kind as 'request' | 'folder', t.id, t.preview, draft);
      if (key) {
        keys.set(old, key);
      }
    }
    const active = keys.get(session.active);
    if (active && !this.tabs.activeKey()) {
      this.tabs.activate(active);
    }
  }
}
