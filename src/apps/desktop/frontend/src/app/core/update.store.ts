import { DestroyRef, Injectable, computed, inject, signal } from '@angular/core';
import { Browser, Events } from '@wailsio/runtime';
import { UpdateService, UpdateState } from '@bindings/apps/desktop';

import { BackendError, backendError } from './backend-error';

/** Wails' updater reports the download with this event: { written, total }. */
export const DOWNLOAD_PROGRESS = 'wails:updater:download-progress';

/**
 * The auto-update as Go sees it (docs/adr/0006-auto-update.md): Go checks
 * GitHub at launch and twice a day, and says update.changed after each step.
 * A release found opens the update dialog, once per version and launch.
 */
@Injectable({ providedIn: 'root' })
export class UpdateStore {
  readonly state = signal<UpdateState | null>(null);
  readonly error = signal<BackendError | null>(null);
  /** The download, 0 to 1, while installing. */
  readonly progress = signal(0);
  /** The update dialog is open. */
  readonly open = signal(false);

  /** A newer release, shown in the top bar. */
  readonly available = computed(() => this.state()?.available ?? null);
  /** The release the dialog opened for by itself. */
  private announced = '';

  constructor() {
    const offs = [
      Events.On('update.changed', (e) => this.setState(e.data as UpdateState)),
      Events.On(DOWNLOAD_PROGRESS, (e) => {
        const p = e.data as { written: number; total: number } | null;
        if (p?.total) {
          this.progress.set(Math.min(1, p.written / p.total));
        }
      }),
    ];
    inject(DestroyRef).onDestroy(() => offs.forEach((off) => off()));
    void this.refresh();
  }

  private setState(state: UpdateState): void {
    this.state.set(state);
    const version = state.available?.version;
    if (version && version !== this.announced) {
      this.announced = version;
      this.open.set(true);
    }
  }

  async refresh(): Promise<void> {
    try {
      this.setState(await UpdateService.GetUpdateState());
    } catch (err) {
      this.error.set(backendError(err));
    }
  }

  async check(): Promise<void> {
    this.error.set(null);
    try {
      this.setState(await UpdateService.CheckForUpdates());
    } catch (err) {
      this.error.set(backendError(err));
      void this.refresh();
    }
  }

  /** Downloads, checks and installs the release, then Otter restarts. */
  async install(): Promise<void> {
    this.error.set(null);
    this.progress.set(0);
    try {
      await UpdateService.InstallUpdate();
    } catch (err) {
      this.error.set(backendError(err));
    }
  }

  async setAutoCheck(on: boolean): Promise<void> {
    try {
      await UpdateService.SetAutoCheck(on);
      await this.refresh();
    } catch (err) {
      this.error.set(backendError(err));
    }
  }

  /** The release's page, to download it by hand. */
  openPage(): void {
    const url = this.available()?.url;
    if (url) {
      void Browser.OpenURL(url);
    }
  }
}
