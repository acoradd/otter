import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { Events } from '@wailsio/runtime';

import { WorkspaceStore } from '../core/workspace.store';

/** Where an import starts: a workspace (0: a new one), a folder, files already chosen. */
export interface ImportStart {
  workspaceId: number;
  parentId: number;
  paths: string[];
}

/** What to export: a workspace (folderId 0) or a folder. */
export interface ExportStart {
  workspaceId: number;
  folderId: number;
  name: string;
}

/** The folder to resynchronize with the OpenAPI URL it was imported from. */
export interface ResyncStart {
  folderId: number;
  name: string;
}

/**
 * The import, export and resync dialogs: which one is open and for what.
 * The shell shows them; the sidebar, the tree and dropped files open them.
 */
@Injectable({ providedIn: 'root' })
export class Transfer {
  private readonly workspaces = inject(WorkspaceStore);
  readonly importing = signal<ImportStart | null>(null);
  readonly exporting = signal<ExportStart | null>(null);
  readonly resyncing = signal<ResyncStart | null>(null);

  constructor() {
    // Files dropped on the window open the import, prefilled.
    const off = Events.On('import.filesDropped', (event) => {
      const paths = (event.data as string[] | null) ?? [];
      if (paths.length) {
        this.startImport(this.workspaces.currentId(), 0, paths);
      }
    });
    inject(DestroyRef).onDestroy(off);
  }

  startImport(workspaceId: number, parentId = 0, paths: string[] = []): void {
    this.exporting.set(null);
    this.resyncing.set(null);
    this.importing.set({ workspaceId, parentId, paths });
  }

  startExport(workspaceId: number, folderId: number, name: string): void {
    this.importing.set(null);
    this.resyncing.set(null);
    this.exporting.set({ workspaceId, folderId, name });
  }

  startResync(folderId: number, name: string): void {
    this.importing.set(null);
    this.exporting.set(null);
    this.resyncing.set({ folderId, name });
  }
}
