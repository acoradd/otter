import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { Events } from '@wailsio/runtime';
import {
  BurstProgress,
  BurstView,
  HistoryItem,
  PreScriptView,
  RequestDraft,
  ResponseView,
  SendService,
} from '@bindings/apps/desktop';

import { WorkspaceStore } from './workspace.store';
import { BackendError, backendError } from './backend-error';

/** What the response panel of a request shows. */
export interface SendState {
  sending: boolean;
  response: ResponseView | null;
  error: BackendError | null;
  /** The response comes from the history, not the last send. */
  fromHistory: boolean;
  history: HistoryItem[];
  /** The last burst (the same request sent many times), null after a single send. */
  burst: BurstView | null;
  /** A burst is running: how far it is. */
  progress: BurstProgress | null;
  /** The run of the burst whose response is shown; null shows the burst. */
  burstRun: number | null;
  /** The pre-request script run alone: shown instead of the response. */
  preRun: PreScriptView | null;
  preRunning: boolean;
}

/** How many times, and how many at once, a burst sends the request. */
export interface BurstOptions {
  count: number;
  concurrency: number;
}

const EMPTY: SendState = {
  sending: false,
  response: null,
  error: null,
  fromHistory: false,
  history: [],
  burst: null,
  progress: null,
  burstRun: null,
  preRun: null,
  preRunning: false,
};

/** No burst shown: what a single send or the history leaves. */
const NO_BURST = { burst: null, progress: null, burstRun: null, preRun: null };

/**
 * Sends requests and keeps, per request, the last response and the history.
 * Sending waits for Go: no optimistic state.
 */
@Injectable({ providedIn: 'root' })
export class SendStore {
  private readonly workspaces = inject(WorkspaceStore);
  private readonly states = signal<ReadonlyMap<number, SendState>>(new Map());
  /** The last burst's options, offered again. */
  readonly burstOptions = signal<BurstOptions>({ count: 10, concurrency: 10 });

  constructor() {
    const offs = [
      Events.On('history.changed', (e) => {
        if (this.states().has(e.data)) {
          void this.loadHistory(e.data);
        }
      }),
      Events.On('burst.progress', (e) => {
        const p = e.data as BurstProgress;
        if (this.state(p.key).progress) {
          this.set(p.key, { progress: p });
        }
      }),
    ];
    inject(DestroyRef).onDestroy(() => offs.forEach((off) => off()));
  }

  state(requestId: number): SendState {
    return this.states().get(requestId) ?? EMPTY;
  }

  /** Sends the draft as the editor holds it. */
  async send(requestId: number, draft: RequestDraft): Promise<void> {
    if (this.state(requestId).sending) {
      return;
    }
    this.set(requestId, { sending: true, error: null, ...NO_BURST });
    try {
      // A negative id is a request not saved yet, of the open workspace.
      const response =
        requestId < 0
          ? await SendService.SendDraft(this.workspaces.currentId(), requestId, draft)
          : await SendService.SendRequest(requestId, draft);
      this.set(requestId, { sending: false, response, error: null, fromHistory: false });
    } catch (err) {
      this.set(requestId, {
        sending: false,
        response: null,
        error: backendError(err),
        fromHistory: false,
      });
    }
  }

  /**
   * Sends the draft count times, concurrency at once (SendService.SendBurst):
   * the panel then shows the burst, and each response on demand.
   */
  async sendBurst(requestId: number, draft: RequestDraft, options: BurstOptions): Promise<void> {
    if (this.state(requestId).sending) {
      return;
    }
    this.burstOptions.set(options);
    this.set(requestId, {
      sending: true,
      error: null,
      response: null,
      fromHistory: false,
      burst: null,
      burstRun: null,
      preRun: null,
      progress: { key: requestId, done: 0, total: options.count },
    });
    try {
      const burst = await SendService.SendBurst(
        this.workspaces.currentId(),
        requestId,
        draft,
        options.count,
        options.concurrency,
      );
      this.set(requestId, { sending: false, burst, progress: null });
    } catch (err) {
      this.set(requestId, { sending: false, progress: null, error: backendError(err) });
    }
  }

  /**
   * Runs the pre-request script alone (SendService.RunPreScript): nothing
   * is sent or kept; the panel shows its console and the request it gives.
   */
  async runPreScript(requestId: number, draft: RequestDraft): Promise<void> {
    if (this.state(requestId).preRunning) {
      return;
    }
    this.set(requestId, { preRunning: true });
    try {
      const preRun = await SendService.RunPreScript(this.workspaces.currentId(), requestId, draft);
      this.set(requestId, { preRunning: false, preRun });
    } catch (err) {
      const code = backendError(err).code;
      this.set(requestId, {
        preRunning: false,
        preRun: { console: [], error: code, preview: null },
      });
    }
  }

  /** Back to the response after a run of the pre-request script. */
  closePreRun(requestId: number): void {
    this.set(requestId, { preRun: null });
  }

  /** Shows the response of a run of the burst. */
  async openBurstRun(requestId: number, index: number): Promise<void> {
    try {
      const response = await SendService.GetBurstResponse(requestId, index);
      this.set(requestId, {
        response,
        burstRun: index,
        fromHistory: false,
        error: response.error ? { code: response.error } : null,
      });
    } catch (err) {
      this.set(requestId, { error: backendError(err) });
    }
  }

  /** Back from a run to the burst. */
  closeBurstRun(requestId: number): void {
    this.set(requestId, { burstRun: null, response: null, error: null });
  }

  cancel(requestId: number): void {
    void SendService.CancelRequest(requestId);
  }

  async loadHistory(requestId: number): Promise<void> {
    if (requestId < 0) {
      return; // not saved: no history
    }
    try {
      const history = (await SendService.GetHistory(requestId)) ?? [];
      this.set(requestId, { history });
    } catch (err) {
      this.set(requestId, { error: backendError(err) });
    }
  }

  /** Shows a past send in the panel. */
  async showHistory(requestId: number, entryId: number): Promise<void> {
    try {
      const response = await SendService.GetHistoryResponse(entryId);
      this.set(requestId, {
        response,
        error: response.error ? { code: response.error } : null,
        fromHistory: true,
        ...NO_BURST,
      });
    } catch (err) {
      this.set(requestId, { error: backendError(err) });
    }
  }

  /** Asks where to save the body of a response; the path, "" when cancelled. */
  async saveBody(requestId: number, responseId: number): Promise<string> {
    try {
      return await SendService.SaveResponseBody(responseId);
    } catch (err) {
      this.set(requestId, { error: backendError(err) });
      return '';
    }
  }

  private set(requestId: number, change: Partial<SendState>): void {
    this.states.update((m) =>
      new Map(m).set(requestId, { ...(m.get(requestId) ?? EMPTY), ...change }),
    );
  }
}
