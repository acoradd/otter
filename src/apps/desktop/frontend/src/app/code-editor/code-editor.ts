import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  InjectionToken,
  afterNextRender,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { TranslocoService } from '@jsverse/transloco';
import type * as Monaco from 'monaco-editor';

import { checkBody } from '../core/body-check';
import { VarMap } from '../core/preview.store';
import { AppSettings } from '../core/settings.store';
import { describeVar } from '../core/source-label';

export type CodeLanguage =
  | 'json'
  | 'graphql'
  | 'xml'
  | 'html'
  | 'plaintext'
  | 'javascript'
  | 'shell'
  | 'bat'
  | 'powershell'
  | 'python'
  | 'go'
  | 'java'
  | 'csharp'
  | 'php';

/** {{name}}, as Go reads it. */
const PLACEHOLDER = /\{\{\s*(\$?[\w.-]+)\s*\}\}/g;

/** What hovering {{name}} tells, for each open model (by URI). */
const hovers = new Map<string, (name: string) => string[]>();
const hoverLanguages = new Set<string>();

/** Registers, once per language, the hover that looks up the model's variables. */
function registerHover(m: typeof Monaco, language: string): void {
  if (hoverLanguages.has(language)) {
    return;
  }
  hoverLanguages.add(language);
  m.languages.registerHoverProvider(language, {
    provideHover(model, position) {
      const describe = hovers.get(model.uri.toString());
      if (!describe) {
        return null;
      }
      const line = model.getLineContent(position.lineNumber);
      for (const match of line.matchAll(PLACEHOLDER)) {
        const start = match.index + 1;
        const end = start + match[0].length;
        if (position.column >= start && position.column < end) {
          const [head, ...rest] = describe(match[1]);
          return {
            range: new m.Range(position.lineNumber, start, position.lineNumber, end),
            contents: [{ value: '`' + head + '`' }, ...rest.map((value) => ({ value }))],
          };
        }
      }
      return null;
    },
  });
}

/**
 * Loads Monaco on demand. Tests replace it: jsdom cannot run Monaco, and the
 * editor then stays a plain text area, as it does if Monaco fails to load.
 */
export const MONACO_LOADER = new InjectionToken<() => Promise<typeof Monaco>>('MONACO_LOADER', {
  providedIn: 'root',
  factory: () => {
    // One load for every editor, and for the shell's preload.
    let loading: Promise<typeof Monaco> | null = null;
    return () => (loading ??= import('./monaco').then((m) => m.load()));
  },
});

/** Monaco, wrapped: value in, valueChange out, theme following the app's. */
@Component({
  selector: 'app-code-editor',
  template: `
    <div #host class="host" [class.hidden]="!ready()"></div>
    @if (!ready()) {
      <textarea
        class="fallback"
        spellcheck="false"
        [value]="value()"
        [readOnly]="readOnly()"
        [attr.aria-label]="label()"
        (input)="valueChange.emit($any($event.target).value)"
      ></textarea>
    }
  `,
  styles: `
    :host {
      position: relative;
      display: block;
      text-align: left;
      min-height: 160px;
      border: 1px solid var(--color-border);
      border-radius: var(--radius);
      overflow: hidden;
    }
    .host,
    .fallback {
      position: absolute;
      inset: 0;
    }
    .hidden {
      visibility: hidden;
    }
    .fallback {
      width: 100%;
      height: 100%;
      padding: var(--space-2);
      border: 0;
      background: var(--color-bg);
      font-family: var(--font-mono);
      font-size: var(--text-sm);
      resize: none;
      outline: none;
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CodeEditor {
  readonly value = input('');
  readonly language = input<CodeLanguage>('plaintext');
  readonly readOnly = input(false);
  /** Long lines wrap instead of scrolling sideways. */
  readonly wrap = input(false);
  readonly label = input('');
  /** Variables of the preview: {{name}} is highlighted (red when undefined) and hovered. */
  readonly vars = input<VarMap | null>(null);
  readonly valueChange = output<string>();
  /**
   * The body type to check (json, xml): syntax errors and variables whose
   * value breaks the body are marked, as they will be sent.
   */
  readonly check = input<string | null>(null);
  /** For a GraphQL query: the introspection answer it completes and checks with. */
  readonly graphqlSchema = input<string | null>(null);
  /** Ctrl+B (Cmd+B) in the editor: format asked, as in Postman. */
  readonly formatRequested = output<void>();

  protected readonly ready = signal(false);
  private readonly host = viewChild.required<ElementRef<HTMLElement>>('host');
  private readonly settings = inject(AppSettings);
  private readonly loader = inject(MONACO_LOADER);
  private readonly transloco = inject(TranslocoService);
  private decorations: Monaco.editor.IEditorDecorationsCollection | null = null;
  private monaco: typeof Monaco | null = null;
  private editor: Monaco.editor.IStandaloneCodeEditor | null = null;
  /** True while the editor's text is set from value(), not typed. */
  private setting = false;
  private checkTimer: ReturnType<typeof setTimeout> | undefined;
  /** The GraphQL support, loaded with the first GraphQL query. */
  private gql: Promise<typeof import('./graphql-support')> | null = null;

  constructor() {
    const destroyRef = inject(DestroyRef);
    afterNextRender(() => {
      this.loader().then(
        (m) => {
          if (!destroyRef.destroyed) {
            this.create(m);
          }
        },
        () => undefined, // stays a text area
      );
    });
    destroyRef.onDestroy(() => {
      const model = this.editor?.getModel();
      if (model) {
        hovers.delete(model.uri.toString());
      }
      clearTimeout(this.checkTimer);
      if (model && this.gql) {
        const uri = model.uri.toString();
        void this.gql.then((g) => g.forget(uri));
      }
      model?.dispose();
      this.editor?.dispose();
    });
    effect(() => {
      this.vars();
      this.check();
      this.graphqlSchema();
      this.language();
      untracked(() => {
        this.decorate();
        this.scheduleCheck();
      });
    });

    effect(() => {
      const value = this.value();
      untracked(() => {
        if (this.editor && this.editor.getValue() !== value) {
          this.setting = true;
          this.editor.setValue(value);
          this.setting = false;
        }
      });
    });
    effect(() => {
      const language = this.language();
      untracked(() => {
        const model = this.editor?.getModel();
        if (model && this.monaco) {
          this.monaco.editor.setModelLanguage(model, language);
          registerHover(this.monaco, language);
        }
      });
    });
    effect(() => {
      const readOnly = this.readOnly();
      untracked(() => this.editor?.updateOptions({ readOnly }));
    });
    // The theme follows the app's: forced in the settings, or the system's.
    const media = window.matchMedia?.('(prefers-color-scheme: dark)');
    const applyTheme = () => this.applyTheme();
    media?.addEventListener('change', applyTheme);
    destroyRef.onDestroy(() => media?.removeEventListener('change', applyTheme));
    effect(() => {
      this.settings.value();
      untracked(() => setTimeout(applyTheme)); // after styles.scss switched the tokens
    });
  }

  private create(m: typeof Monaco): void {
    this.monaco = m;
    this.editor = m.editor.create(this.host().nativeElement, {
      value: this.value(),
      language: this.language(),
      readOnly: this.readOnly(),
      wordWrap: this.wrap() ? 'on' : 'off',
      automaticLayout: true,
      minimap: { enabled: false },
      scrollBeyondLastLine: false,
      fontFamily: getComputedStyle(document.documentElement).getPropertyValue('--font-mono'),
      fontSize: 12,
      tabSize: 2,
      ariaLabel: this.label(),
      fixedOverflowWidgets: true,
    });
    this.editor.onDidChangeModelContent(() => {
      this.decorate();
      this.scheduleCheck();
      if (!this.setting) {
        this.valueChange.emit(this.editor!.getValue());
      }
    });
    this.editor.addCommand(m.KeyMod.CtrlCmd | m.KeyCode.KeyB, () => this.formatRequested.emit());
    // Monaco takes Ctrl+Enter (insert a line below): hand it to the app's
    // shortcuts instead, which send the request.
    this.editor.addCommand(m.KeyMod.CtrlCmd | m.KeyCode.Enter, () =>
      this.host().nativeElement.dispatchEvent(
        new KeyboardEvent('keydown', { key: 'Enter', ctrlKey: true, bubbles: true }),
      ),
    );
    this.decorations = this.editor.createDecorationsCollection();
    hovers.set(this.editor.getModel()!.uri.toString(), (name) =>
      describeVar(this.transloco, name, this.vars()?.get(name)),
    );
    registerHover(m, this.language());
    this.decorate();
    this.markIssues();
    this.applyTheme();
    this.ready.set(true);
  }

  /**
   * Replaces the whole text as an edit, so Ctrl+Z brings the previous text
   * back; valueChange follows. false while Monaco is not there.
   */
  replaceAll(text: string): boolean {
    const model = this.editor?.getModel();
    if (!model) {
      return false;
    }
    this.editor!.pushUndoStop();
    this.editor!.executeEdits('format', [{ range: model.getFullModelRange(), text }]);
    this.editor!.pushUndoStop();
    return true;
  }

  private scheduleCheck(): void {
    clearTimeout(this.checkTimer);
    this.checkTimer = setTimeout(() => this.markIssues(), 200);
  }

  /** Marks the issues of the body, as it will be sent. */
  private markIssues(): void {
    const model = this.editor?.getModel();
    const m = this.monaco;
    if (!model || !m) {
      return;
    }
    if (this.language() === 'graphql') {
      this.gql ??= import('./graphql-support');
      const schema = this.graphqlSchema();
      void this.gql.then((g) => {
        if (this.monaco && !model.isDisposed()) {
          g.register(this.monaco);
          g.setSchema(model.uri.toString(), schema);
          g.check(this.monaco, model);
        }
      });
    } else if (this.gql) {
      m.editor.setModelMarkers(model, 'graphql', []);
    }
    const issues = checkBody(this.check() ?? '', model.getValue(), this.vars());
    m.editor.setModelMarkers(
      model,
      'otter-check',
      issues.map((issue) => {
        const start = model.getPositionAt(issue.offset);
        const end = model.getPositionAt(issue.offset + Math.max(issue.length, 1));
        return {
          severity: issue.severity === 'error' ? m.MarkerSeverity.Error : m.MarkerSeverity.Warning,
          message: this.transloco.translate('editor.check.' + issue.code, issue.params ?? {}),
          startLineNumber: start.lineNumber,
          startColumn: start.column,
          endLineNumber: end.lineNumber,
          endColumn: end.column,
        };
      }),
    );
  }

  /** Colours every {{name}}: defined, or in red and wavy when defined nowhere. */
  private decorate(): void {
    const model = this.editor?.getModel();
    const vars = this.vars();
    if (!model || !this.monaco || !this.decorations) {
      return;
    }
    if (!vars) {
      this.decorations.clear();
      return;
    }
    const text = model.getValue();
    const list: Monaco.editor.IModelDeltaDecoration[] = [];
    for (const match of text.matchAll(PLACEHOLDER)) {
      const start = model.getPositionAt(match.index);
      const end = model.getPositionAt(match.index + match[0].length);
      list.push({
        range: new this.monaco.Range(start.lineNumber, start.column, end.lineNumber, end.column),
        options: {
          inlineClassName: vars.get(match[1])?.source ? 'otter-var' : 'otter-var-missing',
        },
      });
    }
    this.decorations.set(list);
  }

  private applyTheme(): void {
    if (!this.monaco) {
      return;
    }
    void import('./monaco').then(({ defineThemes }) => {
      const forced = document.documentElement.dataset['theme'];
      const dark = forced
        ? forced === 'dark'
        : !!window.matchMedia?.('(prefers-color-scheme: dark)').matches;
      defineThemes(this.monaco!);
      this.monaco!.editor.setTheme(dark ? 'otter-dark' : 'otter-light');
    });
  }
}
