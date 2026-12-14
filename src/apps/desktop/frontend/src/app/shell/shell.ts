import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  afterNextRender,
  inject,
  signal,
  viewChild,
} from '@angular/core';
import { TranslocoDirective, TranslocoService } from '@jsverse/transloco';
import { System, Window } from '@wailsio/runtime';
import { AppService, NodeKind } from '@bindings/apps/desktop';

import { MONACO_LOADER } from '../code-editor/code-editor';

import { errorKey } from '../core/error-key';
import { SearchFocus } from '../core/search-focus';
import { AppSettings } from '../core/settings.store';
import { dragResize } from '../core/resize';
import { WorkspaceStore } from '../core/workspace.store';
import { Environments } from '../environments/environments';
import { SettingsMenu } from '../settings-menu/settings-menu';
import { NameForm } from '../shared/name-form';
import { Sidebar } from '../sidebar/sidebar';
import { FolderAnswer, FolderDialog } from '../shared/folder-dialog';
import { TreeStore } from '../core/tree.store';
import { UpdateStore } from '../core/update.store';
import { UpdateDialog } from '../update/update-dialog';
import { SessionStore } from '../core/session.store';
import { SearchPalette } from '../search/search-palette';
import { EnvironmentPicker } from '../topbar/environment-picker';
import { WorkspacePicker } from '../topbar/workspace-picker';
import { FolderTab, RequestTab, Tab, TabsStore, isDirty, tabKey } from '../core/tabs.store';
import { FolderEditor } from '../editors/folder-editor';
import { RequestEditor } from '../editors/request-editor';
import { TabBar } from '../editors/tab-bar';
import { ExportDialog } from '../transfer/export-dialog';
import { ImportDialog } from '../transfer/import-dialog';
import { ResyncDialog } from '../transfer/resync-dialog';
import { Transfer } from '../transfer/transfer';

/**
 * Main window: the top bar (it is the window's title bar, see main.go) with
 * the workspace and environment pickers, the sidebar (search, tree) and the
 * content.
 */
/** The longest pause between the two Shift presses that open the search, in ms. */
export const DOUBLE_SHIFT_MS = 400;

@Component({
  selector: 'app-shell',
  imports: [
    TranslocoDirective,
    Sidebar,
    UpdateDialog,
    FolderDialog,
    SearchPalette,
    WorkspacePicker,
    EnvironmentPicker,
    Environments,
    SettingsMenu,
    NameForm,
    TabBar,
    RequestEditor,
    FolderEditor,
    ImportDialog,
    ExportDialog,
    ResyncDialog,
  ],
  templateUrl: './shell.html',
  styleUrl: './shell.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: {
    '(document:keydown)': 'onKeydown($event)',
    'data-file-drop-target': '',
    '[style.--sidebar-width.px]': 'sidebarWidth()',
  },
})
export class Shell {
  protected readonly store = inject(WorkspaceStore);
  protected readonly tabs = inject(TabsStore);
  protected readonly transfer = inject(Transfer);
  private readonly transloco = inject(TranslocoService);

  // On Windows and Linux the bar holds the window buttons; on macOS the
  // native traffic lights sit at its left.
  protected readonly isMac = System.IsMac();
  protected readonly maximised = signal(false);
  protected readonly version = signal('');
  /** What the content shows next to the sidebar. */
  protected readonly panel = signal<'home' | 'environments' | 'workspace' | 'sync'>('home');
  protected readonly creating = signal(false);
  private readonly requestEditor = viewChild(RequestEditor);
  protected readonly searchFocus = inject(SearchFocus);
  protected readonly tree = inject(TreeStore);
  protected readonly updates = inject(UpdateStore);
  /** Gives each workspace back as it was left, and keeps it. */
  private readonly session = inject(SessionStore);
  /** The new request being saved: where it goes is asked. */
  protected readonly placing = computed(() => {
    const key = this.tabs.placing();
    const tab = key ? this.tabs.tabs().find((t) => tabKey(t) === key) : undefined;
    if (!key || !tab) {
      return null;
    }
    const copy = this.tabs.placingCopy();
    return {
      key,
      copy,
      workspaceId: tab.workspaceId,
      name: tab.name,
      error: tab.error,
      // A copy starts in the request's folder; a new request, by the selection.
      folder: copy
        ? (tab.pathIds?.at(-1) ?? this.tree.selectedFolder())
        : this.tree.selectedFolder(),
    };
  });

  protected async place(key: string, copy: boolean, answer: FolderAnswer): Promise<void> {
    if (!copy) {
      await this.tabs.place(key, answer.folderId, answer.name);
      return;
    }
    const saved = await this.tabs.saveAs(key, answer.folderId, answer.name);
    const tab = saved ? this.tabs.tabs().find((t) => tabKey(t) === saved) : undefined;
    if (tab) {
      // Shown in the tree, where it was saved.
      void this.tree.reveal(tab.pathIds ?? [], { kind: NodeKind.NodeRequest, id: tab.id });
    }
  }
  private readonly settings = inject(AppSettings);
  /** The sidebar's width while dragging its edge; else the remembered one. */
  private readonly draggedWidth = signal<number | null>(null);
  protected readonly sidebarWidth = computed(
    () => this.draggedWidth() ?? this.settings.value()?.sidebarWidth ?? 300,
  );
  /** The tab with unsaved changes the user asked to close. */
  protected readonly closing = signal<Tab | null>(null);
  protected readonly asRequest = (t: Tab) => t as RequestTab;
  protected readonly asFolder = (t: Tab) => t as FolderTab;

  constructor() {
    const refreshMaximised = () => {
      void Window.IsMaximised().then(
        (m) => this.maximised.set(m),
        () => undefined,
      );
    };
    refreshMaximised();
    window.addEventListener('resize', refreshMaximised);
    inject(DestroyRef).onDestroy(() => window.removeEventListener('resize', refreshMaximised));

    void AppService.GetAppInfo().then((info) => this.version.set(info?.version ?? ''));
    void this.store.refresh();

    // Monaco is a few megabytes: load it once the window is drawn, so the
    // first body or script opened is coloured at once.
    const loadMonaco = inject(MONACO_LOADER);
    const destroyRef = inject(DestroyRef);
    afterNextRender(() => {
      const timer = setTimeout(() => void loadMonaco().catch(() => undefined), 300);
      destroyRef.onDestroy(() => clearTimeout(timer));
    });
  }

  protected async createWorkspace(name: string): Promise<void> {
    if (await this.store.create(name)) {
      this.creating.set(false);
    }
  }

  /** Shift twice or Ctrl+Shift+F searches, Ctrl+Enter sends the active request, Ctrl+S saves the active editor, Ctrl+W closes it (Cmd on macOS). */
  protected onKeydown(event: KeyboardEvent): void {
    if (this.isDoubleShift(event)) {
      this.searchFocus.focus();
      return;
    }
    const key = event.key.toLowerCase();
    if (!(event.ctrlKey || event.metaKey) || event.altKey) {
      return;
    }
    const active = this.tabs.active();
    if (event.shiftKey) {
      if (key === 'f') {
        event.preventDefault();
        this.searchFocus.focus();
      } else if (key === 's' && active?.kind === 'request') {
        event.preventDefault();
        this.tabs.askSaveAs(tabKey(active));
      }
      return;
    }
    if (key === 'enter') {
      event.preventDefault();
      this.requestEditor()?.send();
    } else if (key === 's') {
      event.preventDefault();
      if (active) {
        void this.tabs.save(tabKey(active));
      }
    } else if (key === 'w') {
      event.preventDefault();
      if (active) {
        this.requestClose(tabKey(active));
      }
    }
  }

  /** Drags the sidebar's right edge; the width is remembered. */
  protected resizeSidebar(event: PointerEvent): void {
    dragResize(
      event,
      (e) => this.draggedWidth.set(Math.min(640, Math.max(200, e.clientX))),
      () => {
        const w = this.draggedWidth();
        if (w !== null) {
          void this.settings.setPanelSize('sidebar', w).then(() => this.draggedWidth.set(null));
        }
      },
    );
  }

  /** When Shift was last pressed alone, 0 once another key came. */
  private lastShift = 0;

  /** Shift pressed twice in a row, alone, within DOUBLE_SHIFT_MS. */
  private isDoubleShift(event: KeyboardEvent): boolean {
    if (event.key !== 'Shift' || event.ctrlKey || event.metaKey || event.altKey) {
      this.lastShift = 0;
      return false;
    }
    if (event.repeat) {
      return false;
    }
    const now = Date.now();
    const double = this.lastShift > 0 && now - this.lastShift <= DOUBLE_SHIFT_MS;
    this.lastShift = double ? 0 : now;
    return double;
  }

  /** Closes a tab, asking first when it has unsaved changes. */
  protected requestClose(key: string): void {
    const tab = this.tabs.tabs().find((t) => tabKey(t) === key);
    if (tab && isDirty(tab)) {
      this.closing.set(tab);
    } else {
      this.tabs.close(key);
    }
  }

  protected async closeSaving(): Promise<void> {
    const tab = this.closing();
    this.closing.set(null);
    if (tab && (await this.tabs.save(tabKey(tab)))) {
      this.tabs.close(tabKey(tab));
    }
  }

  protected closeDiscarding(): void {
    const tab = this.closing();
    this.closing.set(null);
    if (tab) {
      this.tabs.close(tabKey(tab));
    }
  }

  protected errorKey(code: string): string {
    return errorKey(this.transloco, code);
  }

  protected minimise(): void {
    void Window.Minimise();
  }

  protected toggleMaximise(): void {
    void Window.ToggleMaximise();
  }

  protected close(): void {
    void Window.Close();
  }

  /** Double-click on the bar, outside its controls, maximises or restores the window. */
  protected onTitleDoubleClick(event: MouseEvent): void {
    if (!(event.target as HTMLElement).closest('button, a, select, input, [role="dialog"]')) {
      this.toggleMaximise();
    }
  }
}
