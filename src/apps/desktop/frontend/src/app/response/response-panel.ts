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
import { DomSanitizer } from '@angular/platform-browser';
import { TranslocoDirective, TranslocoService } from '@jsverse/transloco';
import { Clipboard, System } from '@wailsio/runtime';
import { CodeService, RequestDraft } from '@bindings/apps/desktop';

import { BurstView } from './burst-view';
import { CodeEditor, CodeLanguage } from '../code-editor/code-editor';
import { errorKey } from '../core/error-key';
import { formatBytes, formatDateTime, formatDuration, prettyJson } from '../core/format';
import { bodyFormat } from '../core/body-format';
import { prettyMarkup } from '../core/markup';
import { SendStore } from '../core/send.store';
import { TabsStore } from '../core/tabs.store';
import { AppSettings } from '../core/settings.store';
import { PageCspMode, analyzePage, previewDocument } from './preview-page';

type Section = 'body' | 'headers' | 'sent' | 'redirects' | 'console' | 'history';

/** The response of a request: status, timing, size, then body, headers, what was sent, redirects, history. */
@Component({
  selector: 'app-response-panel',
  imports: [TranslocoDirective, CodeEditor, BurstView],
  templateUrl: './response-panel.html',
  styleUrl: './response-panel.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ResponsePanel {
  readonly requestId = input.required<number>();
  protected readonly sends = inject(SendStore);
  private readonly tabs = inject(TabsStore);
  private readonly transloco = inject(TranslocoService);
  protected readonly mod = System.IsMac() ? '⌘' : 'Ctrl';
  /** "Copy as cURL" just copied: says so for a moment. */
  protected readonly copied = signal(false);

  protected readonly section = signal<Section>('body');
  protected readonly pretty = signal(true);
  /** An HTML body drawn, in a sandbox: no request leaves it, scripts only when allowed. */
  protected readonly preview = signal(false);
  protected readonly scripts = signal(false);
  /** Stylesheets, images, fonts and media of the page, loaded when asked. */
  protected readonly resources = signal(false);
  /** What is done with the page's own policy: the setting, until changed here. */
  private readonly chosenCsp = signal<PageCspMode | null>(null);
  protected readonly pageCsp = computed<PageCspMode>(
    () => this.chosenCsp() ?? ((this.settings.value()?.previewPageCsp as PageCspMode) || 'origin'),
  );
  protected readonly previewing = computed(() => this.preview() && this.language() === 'html');
  /** What the page holds that can be allowed: only those badges show. */
  protected readonly page = computed(() =>
    this.previewing()
      ? analyzePage(this.response()?.body ?? '')
      : { scripts: 0, resources: 0, csp: false },
  );
  protected readonly previewDoc = computed(() =>
    this.previewing()
      ? this.sanitizer.bypassSecurityTrustHtml(
          previewDocument(this.response()?.body ?? '', {
            scripts: this.scripts() && this.page().scripts > 0,
            resources: this.resources() && this.page().resources > 0,
            baseUrl: this.response()?.url ?? '',
            pageCsp: this.pageCsp(),
          }),
        )
      : '',
  );
  private readonly settings = inject(AppSettings);

  /** The page's policy: adapted to the response's origin, as written, left out, and round. */
  protected nextCsp(): void {
    const order: PageCspMode[] = ['origin', 'keep', 'ignore'];
    this.chosenCsp.set(order[(order.indexOf(this.pageCsp()) + 1) % order.length]);
  }
  private readonly sanitizer = inject(DomSanitizer);
  protected readonly saved = signal('');
  protected readonly state = computed(() => this.sends.state(this.requestId()));
  protected readonly response = computed(() => this.state().response);
  /** A burst runs, or its summary is shown (no run opened). */
  protected readonly burstShown = computed(() => {
    const s = this.state();
    return !!s.progress || (!!s.burst && s.burstRun === null);
  });
  protected readonly statusClass = computed(() => this.classOf(this.response()?.status ?? 0));
  /** The format: from the Content-Type, else recognized in the content. */
  protected readonly format = computed(() => {
    const r = this.response();
    return bodyFormat(r?.contentType ?? '', r?.bodyKind === 'text' ? r.body : '');
  });
  protected readonly language = computed<CodeLanguage>(() => this.format().format);
  /** JSON, XML and HTML can be shown indented. */
  protected readonly formattable = computed(() => this.language() !== 'plaintext');
  protected readonly body = computed(() => {
    const r = this.response();
    if (!r || r.bodyKind !== 'text') {
      return '';
    }
    if (!this.pretty()) {
      return r.body;
    }
    switch (this.language()) {
      case 'json':
        return prettyJson(r.body);
      case 'html':
        return prettyMarkup(r.body, true);
      case 'xml':
        return prettyMarkup(r.body, false);
    }
    return r.body;
  });

  constructor() {
    // A send stopped by its pre-request script: its console says why.
    effect(() => {
      if (this.response()?.error === 'PRE_SCRIPT_ERROR') {
        untracked(() => this.section.set('console'));
      }
    });
    effect(() => {
      const id = this.requestId();
      untracked(() => {
        this.saved.set('');
        void this.sends.loadHistory(id);
      });
    });
  }

  /** Copies the request, as the editor holds it, as a cURL command: variables and secrets resolved. */
  protected async copyCurl(): Promise<void> {
    const id = this.requestId();
    const tab = this.tabs.tabs().find((t) => t.kind === 'request' && t.id === id);
    if (!tab) {
      return;
    }
    try {
      const options = { replaceVars: true, showSecrets: true };
      const draft = tab.draft as RequestDraft;
      const view =
        id < 0
          ? await CodeService.GenerateDraftCode(tab.workspaceId, draft, 'curl', options)
          : await CodeService.GenerateCode(id, draft, 'curl', options);
      await Clipboard.SetText(view.code);
      this.copied.set(true);
      setTimeout(() => this.copied.set(false), 1500);
    } catch {
      // Nothing copied: the button stays as it was.
    }
  }

  /** s2 for 2xx, s4 for 4xx… */
  protected classOf(status: number): string {
    return status >= 500
      ? 's5'
      : status >= 400
        ? 's4'
        : status >= 300
          ? 's3'
          : status >= 200
            ? 's2'
            : 's1';
  }

  protected lang(): string {
    return this.transloco.getActiveLang();
  }

  protected bytes(n: number): string {
    return formatBytes(n, this.lang());
  }

  protected duration(ms: number): string {
    return formatDuration(ms, this.lang());
  }

  protected dateTime(ms: number): string {
    return formatDateTime(ms, this.lang());
  }

  protected errorKey(code: string): string {
    return errorKey(this.transloco, code);
  }

  protected async save(): Promise<void> {
    const r = this.response();
    if (r) {
      this.saved.set(await this.sends.saveBody(this.requestId(), r.id));
    }
  }

  protected openRun(index: number): void {
    this.saved.set('');
    this.section.set('body');
    void this.sends.openBurstRun(this.requestId(), index);
  }

  protected closePreRun(): void {
    this.sends.closePreRun(this.requestId());
  }

  protected closeRun(): void {
    this.sends.closeBurstRun(this.requestId());
  }

  protected show(entryId: number): void {
    this.saved.set('');
    this.section.set('body');
    void this.sends.showHistory(this.requestId(), entryId);
  }
}
