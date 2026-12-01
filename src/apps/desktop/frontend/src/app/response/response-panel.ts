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

import { CodeEditor, CodeLanguage } from '../code-editor/code-editor';
import { errorKey } from '../core/error-key';
import { formatBytes, formatDateTime, formatDuration, prettyJson } from '../core/format';
import { bodyFormat } from '../core/body-format';
import { prettyMarkup } from '../core/markup';
import { SendStore } from '../core/send.store';
import { TabsStore } from '../core/tabs.store';

type Section = 'body' | 'headers' | 'sent' | 'redirects' | 'console' | 'history';

/** The response of a request: status, timing, size, then body, headers, what was sent, redirects, history. */
@Component({
  selector: 'app-response-panel',
  imports: [TranslocoDirective, CodeEditor],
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
  protected readonly previewing = computed(() => this.preview() && this.language() === 'html');
  protected readonly previewDoc = computed(() =>
    this.previewing()
      ? this.sanitizer.bypassSecurityTrustHtml(
          sandboxed(this.response()?.body ?? '', {
            scripts: this.scripts(),
            resources: this.resources(),
            baseUrl: this.response()?.url ?? '',
          }),
        )
      : '',
  );
  private readonly sanitizer = inject(DomSanitizer);
  protected readonly saved = signal('');
  protected readonly state = computed(() => this.sends.state(this.requestId()));
  protected readonly response = computed(() => this.state().response);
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

  protected show(entryId: number): void {
    this.saved.set('');
    this.section.set('body');
    void this.sends.showHistory(this.requestId(), entryId);
  }
}

/** What an HTML preview may do beyond drawing the page. */
export interface PreviewOptions {
  /** Inline scripts run (never scripts from the network). */
  scripts: boolean;
  /** Stylesheets, images, fonts and media load from the network. */
  resources: boolean;
  /** The response's URL: relative paths of the resources start there. */
  baseUrl: string;
}

/**
 * An HTML body made safe to draw: a Content-Security-Policy, first in the
 * document, lets nothing load from the network (images, styles, scripts,
 * fonts, frames, requests); inline styles and data: images stay. When
 * asked, stylesheets, images, fonts and media load too, relative to the
 * response's URL; scripts from the network and the requests of scripts
 * never do. Inline scripts run only when allowed, and the iframe's sandbox
 * keeps them away from Otter either way.
 */
export function sandboxed(html: string, o: PreviewOptions): string {
  const net = o.resources ? ' http: https:' : '';
  const policy = [
    "default-src 'none'",
    `style-src 'unsafe-inline'${net}`,
    `img-src data:${net}`,
    `font-src data:${net}`,
    `media-src${net || " 'none'"}`,
    `script-src ${o.scripts ? "'unsafe-inline'" : "'none'"}`,
    "form-action 'none'",
  ].join('; ');
  // Drawn as a browser would: light, unless the page says otherwise.
  let head =
    '<meta name="color-scheme" content="light"><style>html{background:#fff;color:#000}</style>';
  if (o.resources && /^https?:\/\//i.test(o.baseUrl)) {
    head = `<base href="${o.baseUrl.replace(/&/g, '&amp;').replace(/"/g, '&quot;')}">` + head;
  }
  return `<meta http-equiv="Content-Security-Policy" content="${policy}">` + head + html;
}
