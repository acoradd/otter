import { DestroyRef, Injectable, computed, inject, signal } from '@angular/core';
import { Events } from '@wailsio/runtime';
import {
  EditorService,
  FolderDraft,
  NodeKind,
  RequestDraft,
  TreeService,
} from '@bindings/apps/desktop';

import { BackendError, backendError } from './backend-error';
import { WorkspaceStore } from './workspace.store';

export type TabKind = 'request' | 'folder';

/** An open editor: what Go saved, and what the user is editing. */
export interface Tab<D = RequestDraft | FolderDraft> {
  kind: TabKind;
  id: number;
  workspaceId: number;
  name: string;
  /** Folders from the root down to the request's folder, or to the folder itself. */
  path: string[];
  /** Their IDs: what the tree opens to locate the tab's node. */
  pathIds?: number[];
  saved: D;
  draft: D;
  error: BackendError | null;
  /**
   * A preview tab (one click in the tree): the next preview replaces it.
   * Editing it, or a double click, keeps it.
   */
  preview?: boolean;
  /** A folder's: how many folders and requests its variables and headers apply to. */
  scope?: { folders: number; requests: number };
  /**
   * The saved version changed elsewhere (a synced folder, a pull) under
   * unsaved changes: the version they started from. Nothing is overwritten
   * until the user picks one.
   */
  outdatedFrom?: D;
  /** The unsaved changes dropped by "take the saved version", for an undo. */
  discarded?: D;
  /** Deleted elsewhere with unsaved changes: kept as a request not saved yet. */
  orphaned?: boolean;
}

export type RequestTab = Tab<RequestDraft>;
export type FolderTab = Tab<FolderDraft>;

export const tabKey = (t: { kind: TabKind; id: number }): string => `${t.kind}:${t.id}`;

/** A request not saved yet has a negative id, until Ctrl+S places it in a folder. */
export const isNew = (t: { id: number }): boolean => t.id < 0;

/** What a new request starts with: Go's defaults (store.RequestEdit). */
export const newDraft = (): RequestDraft => ({
  method: 'GET',
  url: '',
  bodyType: 'none',
  body: '',
  bodyFile: '',
  preScript: '',
  graphqlVariables: '',
  postScript: '',
  encodeUrl: true,
  followRedirects: true,
  maxRedirects: 10,
  timeoutMs: 30000,
  vars: [],
  headers: [],
  bodyFields: [],
  disabledParams: [],
});

let nextNewId = -1;
export const isDirty = (t: Tab): boolean => JSON.stringify(t.draft) !== JSON.stringify(t.saved);

const same = (a: unknown, b: unknown): boolean => JSON.stringify(a) === JSON.stringify(b);

/**
 * The editors open in tabs, per workspace. Drafts live here until saved
 * (Ctrl+S); Go's events refresh what is not being edited.
 */
@Injectable({ providedIn: 'root' })
export class TabsStore {
  private readonly workspaces = inject(WorkspaceStore);

  private readonly all = signal<Tab[]>([]);
  /** The active tab of each workspace. */
  private readonly activeKeys = signal<ReadonlyMap<number, string>>(new Map());

  readonly tabs = computed(() =>
    this.all().filter((t) => t.workspaceId === this.workspaces.currentId()),
  );
  /** The new request waiting for a folder to be saved in (Ctrl+S), as a tab key. */
  readonly placing = signal<string | null>(null);
  /** The request being placed is saved as a copy ("Save as…"), not for the first time. */
  readonly placingCopy = signal(false);

  readonly activeKey = computed(() => this.activeKeys().get(this.workspaces.currentId()) ?? '');
  readonly active = computed(() => this.tabs().find((t) => tabKey(t) === this.activeKey()) ?? null);

  constructor() {
    const offs = [
      Events.On('request.changed', (e) => void this.refresh('request', e.data)),
      Events.On('folder.changed', (e) => void this.refresh('folder', e.data)),
      // Renamed, moved, deleted: names, paths and existence of open tabs.
      Events.On('tree.changed', (e) => {
        for (const t of this.all().filter((t) => t.workspaceId === e.data.workspaceId)) {
          void this.refresh(t.kind, t.id);
        }
      }),
    ];
    inject(DestroyRef).onDestroy(() => offs.forEach((off) => off()));
  }

  /**
   * Opens an editor, or brings it to the front. As a preview, it takes the
   * place of the workspace's preview tab, if one has no changes; else it
   * is kept (and an open preview of it is kept too).
   */
  async open(kind: TabKind, id: number, options: { preview?: boolean } = {}): Promise<void> {
    const key = tabKey({ kind, id });
    const preview = !!options.preview;
    if (!this.all().some((t) => tabKey(t) === key)) {
      const tab = await this.load(kind, id);
      if (!tab) {
        return;
      }
      tab.preview = preview;
      if (!this.all().some((t) => tabKey(t) === key)) {
        const ws = tab.workspaceId;
        const old = preview
          ? this.all().find((t) => t.workspaceId === ws && t.preview && !isDirty(t))
          : undefined;
        this.all.update((tabs) => (old ? tabs.map((t) => (t === old ? tab : t)) : [...tabs, tab]));
      }
    } else if (!preview) {
      this.pin(key);
    }
    this.activate(key);
  }

  /** Opens a request not saved yet, in no folder: saving it asks where. */
  openNew(name: string): void {
    const draft = newDraft();
    const tab: Tab = {
      kind: 'request',
      id: nextNewId--,
      workspaceId: this.workspaces.currentId(),
      name,
      path: [],
      saved: draft,
      draft,
      error: null,
    };
    this.all.update((tabs) => [...tabs, tab]);
    this.activate(tabKey(tab));
  }

  /**
   * Saves a new request in a folder, under a name: it becomes a request
   * like any other, in the same tab place.
   */
  /** Asks where to save a request as another one ("Save as…"). */
  askSaveAs(key: string): void {
    const tab = this.all().find((t) => tabKey(t) === key);
    if (tab?.kind === 'request') {
      this.placingCopy.set(!isNew(tab));
      this.placing.set(key);
    }
  }

  /** The placing dialog was cancelled. */
  cancelPlacing(): void {
    this.placing.set(null);
    this.placingCopy.set(false);
  }

  /**
   * Saves a request, as it is edited, as a new request in a folder ("Save
   * as…"). The tab becomes the new request; the original stays as it was
   * saved. A request not saved yet is simply placed. Returns the new key.
   */
  async saveAs(key: string, folderId: number, name: string): Promise<string | null> {
    const tab = this.all().find((t) => tabKey(t) === key);
    if (!tab || tab.kind !== 'request') {
      return null;
    }
    if (isNew(tab)) {
      return (await this.place(key, folderId, name)) ? this.activeKey() || null : null;
    }
    try {
      const id = await TreeService.CreateRequest(folderId, name);
      await EditorService.SaveRequest(id, tab.draft as RequestDraft);
      const fresh = await this.load('request', id);
      if (!fresh) {
        return null;
      }
      this.all.update((tabs) => tabs.map((t) => (tabKey(t) === key ? fresh : t)));
      if (this.activeKey() === key) {
        this.activate(tabKey(fresh));
      }
      this.cancelPlacing();
      return tabKey(fresh);
    } catch (err) {
      this.setTab(key, (t) => ({ ...t, error: backendError(err) }));
      return null;
    }
  }

  async place(key: string, folderId: number, name: string): Promise<boolean> {
    const tab = this.all().find((t) => tabKey(t) === key);
    if (!tab || !isNew(tab)) {
      return false;
    }
    try {
      const id = await TreeService.CreateRequest(folderId, name);
      await EditorService.SaveRequest(id, tab.draft as RequestDraft);
      const fresh = await this.load('request', id);
      if (!fresh) {
        return false;
      }
      this.all.update((tabs) => tabs.map((t) => (tabKey(t) === key ? fresh : t)));
      if (this.activeKey() === key) {
        this.activate(tabKey(fresh));
      }
      this.placing.set(null);
      return true;
    } catch (err) {
      this.setTab(key, (t) => ({ ...t, error: backendError(err) }));
      return false;
    }
  }

  /**
   * Opens a tab again as it was left (session.store.ts): with its unsaved
   * draft, if any. Returns its key, or null when it is gone.
   */
  async restore(
    kind: TabKind,
    id: number,
    preview: boolean,
    draft?: RequestDraft | FolderDraft | null,
  ): Promise<string | null> {
    const key = tabKey({ kind, id });
    if (this.all().some((t) => tabKey(t) === key)) {
      return key;
    }
    const tab = await this.load(kind, id, true);
    if (!tab || tab === 'gone') {
      return null;
    }
    tab.preview = preview && !draft;
    if (draft) {
      tab.draft = draft;
    }
    this.all.update((tabs) => (tabs.some((t) => tabKey(t) === key) ? tabs : [...tabs, tab]));
    return key;
  }

  /** Opens again a request that was not saved yet; returns its new key. */
  restoreNew(name: string, draft: RequestDraft): string {
    const tab: Tab = {
      kind: 'request',
      id: nextNewId--,
      workspaceId: this.workspaces.currentId(),
      name,
      path: [],
      saved: newDraft(),
      draft,
      error: null,
    };
    this.all.update((tabs) => [...tabs, tab]);
    return tabKey(tab);
  }

  /** Keeps a preview tab: the next preview no longer replaces it. */
  pin(key: string): void {
    this.setTab(key, (t) => (t.preview ? { ...t, preview: false } : t));
  }

  activate(key: string): void {
    this.activeKeys.update((m) => new Map(m).set(this.workspaces.currentId(), key));
  }

  /** Replaces the draft of a tab (the editors call it on every change). */
  edit<D extends RequestDraft | FolderDraft>(key: string, change: (draft: D) => D): void {
    this.all.update((tabs) =>
      tabs.map((t) =>
        tabKey(t) === key
          ? { ...t, draft: change(t.draft as D), error: null, preview: false, discarded: undefined }
          : t,
      ),
    );
  }

  revert(key: string): void {
    this.all.update((tabs) =>
      tabs.map((t) => (tabKey(t) === key ? { ...t, draft: t.saved, error: null } : t)),
    );
  }

  /** Saves a tab. Go checks it; a refusal stays on the tab as an error code. */
  async save(key: string): Promise<boolean> {
    const tab = this.all().find((t) => tabKey(t) === key);
    if (tab && isNew(tab)) {
      this.placing.set(key); // the shell asks where
      return false;
    }
    if (!tab || !isDirty(tab)) {
      return true;
    }
    try {
      if (tab.kind === 'request') {
        await EditorService.SaveRequest(tab.id, tab.draft as RequestDraft);
      } else {
        await EditorService.SaveFolder(tab.id, tab.draft as FolderDraft);
      }
    } catch (err) {
      this.setTab(key, (t) => ({ ...t, error: backendError(err) }));
      return false;
    }
    // What Go stored (normalised: method upper-cased, blank rows dropped).
    const fresh = await this.load(tab.kind, tab.id);
    if (fresh) {
      this.setTab(key, () => fresh);
    }
    return true;
  }

  /** Closes a tab, unsaved changes included: ask before calling it. */
  close(key: string): void {
    const tabs = this.tabs();
    const index = tabs.findIndex((t) => tabKey(t) === key);
    this.all.update((all) => all.filter((t) => tabKey(t) !== key));
    if (this.activeKey() === key) {
      const next = tabs[index + 1] ?? tabs[index - 1];
      this.activate(next ? tabKey(next) : '');
    }
  }

  /** Refetches a tab from Go: all of it when clean, its name and path when edited. Gone: closed. */
  private async refresh(kind: TabKind, id: number): Promise<void> {
    const key = tabKey({ kind, id });
    if (id < 0 || !this.all().some((t) => tabKey(t) === key)) {
      return;
    }
    const fresh = await this.load(kind, id, true);
    if (fresh === 'gone') {
      const t = this.all().find((x) => tabKey(x) === key);
      if (t && t.kind === 'request' && isDirty(t)) {
        // Deleted elsewhere: its unsaved changes become a request not saved yet.
        const wasActive = this.activeKey() === key;
        const orphan = this.restoreNew(t.name, t.draft as RequestDraft);
        this.setTab(orphan, (o) => ({ ...o, orphaned: true }));
        this.close(key);
        if (wasActive) {
          this.activate(orphan);
        }
        return;
      }
      this.close(key);
      return;
    }
    if (fresh) {
      this.setTab(key, (t) => {
        if (!isDirty(t)) {
          return { ...fresh, error: t.error, preview: t.preview };
        }
        const moved = { ...t, name: fresh.name, path: fresh.path, pathIds: fresh.pathIds };
        if (same(t.saved, fresh.saved)) {
          return moved;
        }
        // Changed elsewhere under unsaved changes; back where they started
        // from (a branch switched back): nothing to choose any more.
        const from = t.outdatedFrom ?? t.saved;
        return {
          ...moved,
          saved: fresh.saved,
          outdatedFrom: same(from, fresh.saved) ? undefined : from,
        };
      });
    }
  }

  /** Changed elsewhere: drops the unsaved changes for the saved version (undoable). */
  takeSaved(key: string): void {
    this.setTab(key, (t) => ({
      ...t,
      discarded: t.draft,
      draft: t.saved,
      outdatedFrom: undefined,
    }));
  }

  /** Changed elsewhere: keeps the unsaved changes; saving writes them over. */
  keepMine(key: string): void {
    this.setTab(key, (t) => ({ ...t, outdatedFrom: undefined }));
  }

  /** Brings back the unsaved changes "take the saved version" dropped. */
  undoTake(key: string): void {
    this.setTab(key, (t) => (t.discarded ? { ...t, draft: t.discarded, discarded: undefined } : t));
  }

  /** Hides the note of a tab whose request was deleted elsewhere. */
  dismissOrphan(key: string): void {
    this.setTab(key, (t) => ({ ...t, orphaned: false }));
  }

  private async load(kind: TabKind, id: number): Promise<Tab | null>;
  private async load(kind: TabKind, id: number, quiet: true): Promise<Tab | null | 'gone'>;
  private async load(kind: TabKind, id: number, quiet = false): Promise<Tab | null | 'gone'> {
    try {
      const view =
        kind === 'request'
          ? await EditorService.GetRequestView(id)
          : await EditorService.GetFolderView(id);
      return {
        kind,
        id,
        workspaceId: view.workspaceId,
        name: view.name,
        path: view.path ?? [],
        pathIds: view.pathIds ?? [],
        saved: view.draft,
        draft: view.draft,
        error: null,
        ...('folders' in view ? { scope: { folders: view.folders, requests: view.requests } } : {}),
      };
    } catch (err) {
      const e = backendError(err);
      if (quiet && e.code === 'NOT_FOUND') {
        return 'gone';
      }
      this.workspaces.error.set(e);
      return null;
    }
  }

  private setTab(key: string, change: (t: Tab) => Tab): void {
    this.all.update((tabs) => tabs.map((t) => (tabKey(t) === key ? change(t) : t)));
  }
}

/** The tab kind of a tree node. */
export const kindOf = (kind: NodeKind): TabKind =>
  kind === NodeKind.NodeFolder ? 'folder' : 'request';
