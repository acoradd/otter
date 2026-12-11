// Loaded on demand (code-editor.ts): Monaco and its languages, workers and
// stylesheet stay out of the app's start.
import * as monaco from 'monaco-editor';

type Monaco = typeof monaco;

declare global {
  interface Window {
    MonacoEnvironment?: { getWorker(workerId: string, label: string): Worker };
  }
}

window.MonacoEnvironment = {
  getWorker(_: string, label: string): Worker {
    switch (label) {
      case 'json':
        return new Worker(new URL('./json.worker', import.meta.url), { type: 'module' });
      case 'typescript':
      case 'javascript':
        return new Worker(new URL('./ts.worker', import.meta.url), { type: 'module' });
      default:
        return new Worker(new URL('./editor.worker', import.meta.url), { type: 'module' });
    }
  },
};

/** Monaco's stylesheet, built apart (angular.json, bundle "monaco"). */
function loadStyles(): void {
  if (!document.querySelector('link[data-monaco]')) {
    const link = document.createElement('link');
    link.rel = 'stylesheet';
    link.href = 'monaco.css';
    link.dataset['monaco'] = '';
    document.head.appendChild(link);
  }
}

/** A color token of styles.scss, as Monaco wants it (#rrggbb). */
function token(name: string): string {
  const value = getComputedStyle(document.documentElement).getPropertyValue(name).trim();
  return /^#[0-9a-f]{6}$/i.test(value) ? value : '#000000';
}

/** The Otter themes, from the current design tokens. */
export function defineThemes(m: Monaco): void {
  const common = (dark: boolean): monaco.editor.IStandaloneThemeData => ({
    base: dark ? 'vs-dark' : 'vs',
    inherit: true,
    rules: [],
    colors: {
      'editor.background': token('--color-bg'),
      'editor.foreground': token('--color-text'),
      'editorLineNumber.foreground': token('--color-text-muted'),
      'editorCursor.foreground': token('--color-accent'),
      // Opaque hovers: a variable's value must be readable over the code.
      'editorHoverWidget.background': token('--color-surface'),
      'editorHoverWidget.border': token('--color-border'),
      'editorHoverWidget.foreground': token('--color-text'),
      'editorWidget.background': token('--color-surface'),
    },
  });
  m.editor.defineTheme('otter-dark', common(true));
  m.editor.defineTheme('otter-light', common(false));
}

/** What a post-request script sees, for completion and hovers. */
const SCRIPT_API = `
interface OtterResponse {
  /** HTTP status, e.g. 200. */
  status: number;
  /** Response headers, names in lower case; repeated ones joined with ", ". */
  headers: Record<string, string>;
  /** The body: an object when it is JSON, else the text. */
  body: any;
  /** Duration of the request, in ms. */
  time: number;
  /** A header, whatever its case. */
  getHeader(name: string): string | undefined;
  getStatus(): number;
  getHeaders(): Record<string, string>;
  getBody(): any;
  getResponseTime(): number;
}
interface OtterBru {
  /** Sets a runtime variable: it wins over every other definition, kept between sessions. */
  setVar(name: string, value: unknown): void;
  /** A variable as resolved for this request, runtime ones included. */
  getVar(name: string): string | undefined;
  /** Same as setVar: writes a runtime variable, the environment is not changed. */
  setEnvVar(name: string, value: unknown): void;
  /** A variable of the active environment. */
  getEnvVar(name: string): string | undefined;
}
/** The response. */
declare const res: OtterResponse;
/** Otter's variables (Bruno-compatible). */
declare const bru: OtterBru;
`;

let scriptApiAdded = false;

export function load(): Monaco {
  loadStyles();
  if (!scriptApiAdded) {
    scriptApiAdded = true;
    // monaco.typescript since 0.5x, monaco.languages.typescript before.
    type Defaults = { javascriptDefaults?: { addExtraLib(src: string, uri: string): void } };
    const m = monaco as unknown as { typescript?: Defaults; languages: { typescript?: Defaults } };
    const js = (m.typescript ?? m.languages.typescript)?.javascriptDefaults;
    js?.addExtraLib(SCRIPT_API, 'ts:otter/script-api.d.ts');
    // Bodies are checked by Otter (core/body-check.ts), {{variables}} included.
    monaco.json.jsonDefaults.setDiagnosticsOptions({ validate: false });
    // Each language's tokenizer is its own chunk, fetched on first use: an
    // editor opened before it arrives shows plain text for a moment.
    for (const language of ['javascript', 'json', 'xml', 'html', 'graphql']) {
      void monaco.editor.colorize('', language, {}).catch(() => undefined);
    }
  }
  return monaco;
}
