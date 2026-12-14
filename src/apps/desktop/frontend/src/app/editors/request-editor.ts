import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  input,
  signal,
  viewChild,
} from '@angular/core';
import { TranslocoDirective, TranslocoService } from '@jsverse/transloco';
import {
  BodyFieldRow,
  EditorService,
  HeaderRow,
  ParamRow,
  RequestDraft,
  VarRow,
  ImportService,
  NodeKind,
} from '@bindings/apps/desktop';
import { SourceKind } from '@bindings/internal/resolve';
import { System } from '@wailsio/runtime';

import { CodeEditor, CodeLanguage } from '../code-editor/code-editor';
import { FORMATTABLE, formatBody } from '../core/json-format';
import { SendStore } from '../core/send.store';
import { ResponsePanel } from '../response/response-panel';
import { CodePanel } from '../codegen/code-panel';
import { BackendError, backendError } from '../core/backend-error';
import { errorKey } from '../core/error-key';
import { PreviewStore, varMap } from '../core/preview.store';
import { RequestTab, TabsStore, isDirty, isNew, tabKey } from '../core/tabs.store';
import { WorkspaceStore } from '../core/workspace.store';
import { TreeStore } from '../core/tree.store';
import { AppSettings } from '../core/settings.store';
import { dragResize } from '../core/resize';
import { VarInput } from '../shared/var-input';
import { BodyFields } from './body-fields';
import { MergedHeaders } from './merged-headers';
import { MergedVars } from './merged-vars';
import { GraphqlBody } from './graphql-body';
import { QueryParams } from './query-params';
import { paramsOf } from './params';

export const METHODS = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD', 'OPTIONS'];
export const BODY_TYPES = [
  'none',
  'json',
  'graphql',
  'xml',
  'text',
  'form-urlencoded',
  'multipart',
  'binary',
] as const;
type Section = 'params' | 'headers' | 'vars' | 'body' | 'script' | 'settings';

const LANGUAGES: Record<string, CodeLanguage> = { json: 'json', xml: 'xml', text: 'plaintext' };

/** The request editor: method and URL, then headers, variables, body, script and settings. */
@Component({
  selector: 'app-request-editor',
  imports: [
    TranslocoDirective,
    MergedHeaders,
    MergedVars,
    QueryParams,
    BodyFields,
    CodeEditor,
    VarInput,
    ResponsePanel,
    CodePanel,
    GraphqlBody,
  ],
  host: { '[style.--split]': 'split() + "%"' },
  templateUrl: './request-editor.html',
  styleUrl: './editor.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class RequestEditor {
  readonly tab = input.required<RequestTab>();
  protected readonly tabs = inject(TabsStore);
  private readonly transloco = inject(TranslocoService);

  protected readonly section = signal<Section>('params');
  /** Which script the Scripts tab shows: before sending, or after the response. */
  protected readonly scriptKind = signal<'pre' | 'post'>('pre');
  protected readonly scriptKinds = ['pre', 'post'] as const;
  protected readonly preRunning = computed(() => this.sends.state(this.tab().id).preRunning);
  /** How a variable set by the pre-request script is used, in its hint. */
  protected readonly varExample = '{{orderId}}';
  private readonly sends = inject(SendStore);
  private readonly workspaces = inject(WorkspaceStore);
  protected readonly sending = computed(() => this.sends.state(this.tab().id).sending);
  /** Height of the request part, in % of the editor; the response gets the rest. */
  private readonly settings = inject(AppSettings);
  /** The split while dragging; else the remembered one. */
  private readonly dragged = signal<number | null>(null);
  protected readonly split = computed(
    () => this.dragged() ?? this.settings.value()?.responseSplit ?? 55,
  );
  /** The body editor, to format it as an edit (undoable). */
  private readonly bodyEditor = viewChild<CodeEditor>('bodyEditor');
  /** The body type can be formatted (JSON, XML). */
  protected readonly formattable = computed(() => FORMATTABLE.has(this.draft().bodyType));
  /** The last format failed: the body is not valid for its type. */
  protected readonly formatFailed = signal(false);
  /** The "send many times" form is open. */
  protected readonly burstOpen = signal(false);
  protected readonly burstCount = signal(this.sends.burstOptions().count);
  protected readonly burstConcurrency = signal(this.sends.burstOptions().concurrency);
  protected readonly burstValid = computed(
    () =>
      this.burstCount() >= 1 &&
      this.burstCount() <= 1000 &&
      this.burstConcurrency() >= 1 &&
      this.burstConcurrency() <= 100,
  );
  /** The Generate code panel is open. */
  protected readonly codeOpen = signal(false);
  /** The notice after a cURL paste: what was ignored, and the draft to go back to. */
  protected readonly pasteNotice = signal<{
    ignored: string[];
    previous: RequestDraft | null;
    error: BackendError | null;
    summary?: PasteSummary;
  } | null>(null);
  private noticeTimer: ReturnType<typeof setTimeout> | undefined;
  protected readonly bodyTypes = BODY_TYPES;
  protected readonly draft = computed(() => this.tab().draft);
  protected readonly key = computed(() => tabKey(this.tab()));
  private readonly tree = inject(TreeStore);

  /** Shows the request in the tree, and gives the tree the focus. */
  protected locate(): void {
    const t = this.tab();
    void this.tree.locate(t.pathIds ?? [], { kind: NodeKind.NodeRequest, id: t.id });
  }
  protected readonly dirty = computed(() => isDirty(this.tab()));
  /** The standard methods, and the request's own when it is another one. */
  protected readonly methods = computed(() => {
    const m = this.draft().method;
    return METHODS.includes(m) ? METHODS : [...METHODS, m];
  });
  private readonly previews = inject(PreviewStore);
  protected readonly preview = computed(() => this.previews.of(this.tab()));
  protected readonly vars = computed(() => varMap(this.preview()));
  /** Headers sent and variables defined, and where undefined variables are used. */
  protected readonly counts = computed(() => {
    const p = this.preview();
    const missing = (p?.vars ?? []).filter((v) => !v.source);
    const usedIn = (prefixes: string[]) =>
      missing.filter((v) =>
        (v.usedIn ?? []).some((u) => prefixes.some((x) => u === x || u.startsWith(x + ':'))),
      ).length;
    const local = (s?: { kind: string } | null) => s?.kind === SourceKind.SourceRequest;
    const headers = (p?.headers ?? []).filter((h) => !h.ignored);
    const vars = (p?.vars ?? []).filter((v) => v.source);
    return {
      // Defined here + inherited (folders, environment, automatic).
      headers: {
        local: headers.filter((h) => local(h.source)).length,
        inherited: headers.filter((h) => !local(h.source)).length,
      },
      vars: {
        local: vars.filter((v) => local(v.source)).length,
        inherited: vars.filter((v) => !local(v.source)).length,
      },
      missing: missing.length,
      missingHeaders: usedIn(['header']),
      missingBody: usedIn(['body', 'field', 'file']),
    };
  });
  /** Query parameters sent (with a name). */
  protected readonly paramCount = computed(
    () =>
      paramsOf(this.draft().url, this.draft().disabledParams).filter((p) => p.enabled && p.key)
        .length,
  );
  /** Warnings other than undefined variables (they are highlighted where used). */
  protected readonly warnings = computed(() =>
    (this.preview()?.warnings ?? []).filter((w) => w.code !== 'UNRESOLVED_VAR'),
  );
  protected readonly language = computed(() => LANGUAGES[this.draft().bodyType] ?? 'plaintext');
  protected readonly urlPlaceholder = 'https://api.example.com/v1/users';
  protected readonly mod = System.IsMac() ? '⌘' : 'Ctrl';
  /** Where the request sits: the workspace, then its folders. */
  /** Not saved yet: in no folder until Ctrl+S places it. */
  protected readonly isNew = computed(() => isNew(this.tab()));
  protected readonly crumbs = computed(() => [
    this.workspaces.view()?.name ?? '',
    ...this.tab().path,
  ]);
  /** "3 + 5": defined here, plus inherited; only one number when one side is empty. */
  protected countText(c: { local: number; inherited: number }): string {
    if (!c.local || !c.inherited) {
      return String(c.local + c.inherited);
    }
    return `${c.local} + ${c.inherited}`;
  }

  protected edit(change: Partial<RequestDraft>): void {
    this.tabs.edit<RequestDraft>(tabKey(this.tab()), (d) => ({ ...d, ...change }));
  }

  protected setParams(change: { url: string; disabledParams: ParamRow[] }): void {
    this.edit(change);
  }

  protected setHeaders(headers: HeaderRow[]): void {
    this.edit({ headers });
  }

  protected setVars(vars: VarRow[]): void {
    this.edit({ vars });
  }

  protected setFields(bodyFields: BodyFieldRow[]): void {
    this.edit({ bodyFields });
  }

  /** Indents the body for its type; Ctrl+Z undoes it. Nothing changes when it is not valid. */
  protected formatBody(): void {
    const d = this.draft();
    if (!FORMATTABLE.has(d.bodyType)) {
      return;
    }
    const pretty = formatBody(d.bodyType, d.body);
    this.formatFailed.set(pretty === null && d.body.trim() !== '');
    if (pretty === null || pretty === d.body) {
      return;
    }
    if (!this.bodyEditor()?.replaceAll(pretty)) {
      this.edit({ body: pretty });
    }
  }

  /** Changing the body type keeps the other types' content; file fields only travel in multipart. */
  protected setBodyType(bodyType: string): void {
    this.formatFailed.set(false);
    const fields = this.draft().bodyFields ?? [];
    this.edit({
      // GraphQL is sent with POST.
      ...(bodyType === 'graphql' && this.draft().method === 'GET' ? { method: 'POST' } : {}),
      bodyType,
      bodyFields:
        bodyType === 'multipart' ? fields : fields.map((f) => (f.file ? { ...f, file: false } : f)),
    });
  }

  protected async chooseBodyFile(): Promise<void> {
    const path = await EditorService.ChooseFile(this.draft().bodyFile);
    if (path) {
      this.edit({ bodyFile: path });
    }
  }

  protected number(value: string, fallback: number): number {
    const n = Number.parseInt(value, 10);
    return Number.isFinite(n) ? n : fallback;
  }

  /**
   * A curl command pasted in the URL bar becomes the request: method, URL,
   * headers, body and settings are replaced (variables and script stay),
   * nothing is saved, and the notice offers to undo it.
   */
  protected async onPaste(event: ClipboardEvent): Promise<void> {
    const text = event.clipboardData?.getData('text/plain') ?? '';
    if (!/^\s*curl(\.exe)?\s/i.test(text)) {
      return;
    }
    event.preventDefault();
    const previous = this.draft();
    try {
      const parsed = await ImportService.ParseCurl(text);
      this.tabs.edit<RequestDraft>(tabKey(this.tab()), () => ({
        ...parsed.draft,
        vars: previous.vars,
        preScript: previous.preScript,
        postScript: previous.postScript,
      }));
      this.showNotice({
        ignored: parsed.ignored ?? [],
        previous,
        error: null,
        summary: summarize(parsed.draft),
      });
    } catch (err) {
      this.showNotice({ ignored: [], previous: null, error: backendError(err) });
    }
  }

  protected undoPaste(): void {
    const previous = this.pasteNotice()?.previous;
    if (previous) {
      this.tabs.edit<RequestDraft>(tabKey(this.tab()), () => previous);
    }
    this.pasteNotice.set(null);
  }

  private showNotice(notice: {
    ignored: string[];
    previous: RequestDraft | null;
    error: BackendError | null;
    summary?: PasteSummary;
  }): void {
    clearTimeout(this.noticeTimer);
    this.pasteNotice.set(notice);
    this.noticeTimer = setTimeout(() => this.pasteNotice.set(null), 12_000);
  }

  /** Runs the pre-request script alone: its result shows in the response panel. */
  protected runPreScript(): void {
    void this.sends.runPreScript(this.tab().id, this.draft());
  }

  send(): void {
    void this.sends.send(this.tab().id, this.draft());
  }

  /** Sends the request many times at once; the response panel shows the burst. */
  protected sendBurst(): void {
    if (!this.burstValid()) {
      return;
    }
    this.burstOpen.set(false);
    void this.sends.sendBurst(this.tab().id, this.draft(), {
      count: this.burstCount(),
      concurrency: this.burstConcurrency(),
    });
  }

  protected cancel(): void {
    this.sends.cancel(this.tab().id);
  }

  /** Drags the splitter between the request and its response; the split is remembered. */
  protected startResize(event: PointerEvent): void {
    const host = (event.target as HTMLElement).parentElement!;
    const box = host.getBoundingClientRect();
    dragResize(
      event,
      (e) => {
        if (box.height > 0) {
          this.dragged.set(Math.min(85, Math.max(20, ((e.clientY - box.top) / box.height) * 100)));
        }
      },
      () => {
        const size = this.dragged();
        if (size !== null) {
          void this.settings.setPanelSize('responseSplit', size).then(() => this.dragged.set(null));
        }
      },
    );
  }

  protected save(): void {
    void this.tabs.save(tabKey(this.tab()));
  }

  protected revert(): void {
    this.tabs.revert(tabKey(this.tab()));
  }

  protected errorKey(code: string): string {
    return errorKey(this.transloco, code);
  }
}

/** What a pasted curl command became, for the toast. */
interface PasteSummary {
  method: string;
  params: number;
  headers: number;
  /** The body type, "" without one. */
  body: string;
}

function summarize(d: RequestDraft): PasteSummary {
  const query = d.url.split('?')[1]?.split('#')[0] ?? '';
  return {
    method: d.method,
    params: query ? query.split('&').filter(Boolean).length : 0,
    headers: (d.headers ?? []).filter((h) => h.enabled && h.key).length,
    body: d.bodyType === 'none' ? '' : d.bodyType,
  };
}
