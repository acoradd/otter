// GraphQL in Monaco, loaded only when a GraphQL body is opened: completion,
// hovers and checks from the schema fetched by introspection
// (graphql-language-service). Without a schema, only the syntax is checked.
import type * as Monaco from 'monaco-editor';
import { GraphQLSchema, buildClientSchema } from 'graphql';
import {
  CompletionItemKind,
  Position,
  getAutocompleteSuggestions,
  getDiagnostics,
  getHoverInformation,
} from 'graphql-language-service';

/** The schema of each open model (by URI). */
const schemas = new Map<string, GraphQLSchema | null>();
let registered = false;

/** {{name}}, as Go reads it. */
const PLACEHOLDER = /\{\{\s*\$?[\w.-]+\s*\}\}/g;

/**
 * The query with each {{variable}} replaced by a value of the same length
 * (Go replaces it before sending): positions stay, the parser goes on.
 */
function masked(text: string): { text: string; spans: [number, number][] } {
  const spans: [number, number][] = [];
  const out = text.replace(PLACEHOLDER, (m, offset: number) => {
    spans.push([offset, offset + m.length]);
    return '0' + ' '.repeat(m.length - 1);
  });
  return { text: out, spans };
}

/** Reads an introspection answer ({"data": {"__schema": …}}); null if it cannot. */
export function schemaOf(json: string | null | undefined): GraphQLSchema | null {
  if (!json) {
    return null;
  }
  try {
    const answer = JSON.parse(json) as { data?: unknown };
    return buildClientSchema((answer.data ?? answer) as never, { assumeValid: true });
  } catch {
    return null;
  }
}

/** Sets the schema a model completes and checks with. */
export function setSchema(uri: string, json: string | null | undefined): void {
  schemas.set(uri, schemaOf(json));
}

export function forget(uri: string): void {
  schemas.delete(uri);
}

const KINDS: Partial<Record<number, number>> = {};

/** Registers, once, the completion and hover of the graphql language. */
export function register(m: typeof Monaco): void {
  if (registered) {
    return;
  }
  registered = true;
  const k = m.languages.CompletionItemKind;
  Object.assign(KINDS, {
    [CompletionItemKind.Field]: k.Field,
    [CompletionItemKind.Method]: k.Method,
    [CompletionItemKind.Function]: k.Function,
    [CompletionItemKind.Variable]: k.Variable,
    [CompletionItemKind.Class]: k.Class,
    [CompletionItemKind.Interface]: k.Interface,
    [CompletionItemKind.Keyword]: k.Keyword,
    [CompletionItemKind.EnumMember]: k.EnumMember,
    [CompletionItemKind.TypeParameter]: k.TypeParameter,
    [CompletionItemKind.Constant]: k.Constant,
    [CompletionItemKind.Snippet]: k.Snippet,
  });
  m.languages.registerCompletionItemProvider('graphql', {
    triggerCharacters: [' ', '(', '{', ':', '$', '@', '\n'],
    provideCompletionItems(model, position) {
      const schema = schemas.get(model.uri.toString());
      if (!schema) {
        return { suggestions: [] };
      }
      const word = model.getWordUntilPosition(position);
      const range = new m.Range(
        position.lineNumber,
        word.startColumn,
        position.lineNumber,
        word.endColumn,
      );
      const items = getAutocompleteSuggestions(
        schema,
        masked(model.getValue()).text,
        new Position(position.lineNumber - 1, position.column - 1),
      );
      return {
        suggestions: items.map((i) => ({
          label: i.label,
          kind: KINDS[i.kind ?? 0] ?? k.Text,
          detail: i.detail ?? undefined,
          documentation: typeof i.documentation === 'string' ? i.documentation : undefined,
          insertText: i.insertText ?? i.label,
          insertTextRules:
            i.insertTextFormat === 2
              ? m.languages.CompletionItemInsertTextRule.InsertAsSnippet
              : undefined,
          range,
        })),
      };
    },
  });
  m.languages.registerHoverProvider('graphql', {
    provideHover(model, position) {
      const schema = schemas.get(model.uri.toString());
      if (!schema) {
        return null;
      }
      const info = getHoverInformation(
        schema,
        masked(model.getValue()).text,
        new Position(position.lineNumber - 1, position.column - 1),
      );
      const text = typeof info === 'string' ? info : Array.isArray(info) ? info.join('\n\n') : '';
      return text ? { contents: [{ value: '```graphql\n' + text + '\n```' }] } : null;
    },
  });
}

/** Marks the errors of a query: its syntax, and against the schema when there is one. */
export function check(m: typeof Monaco, model: Monaco.editor.ITextModel): void {
  const { text, spans } = masked(model.getValue());
  if (!text.trim()) {
    m.editor.setModelMarkers(model, 'graphql', []);
    return;
  }
  const schema = schemas.get(model.uri.toString()) ?? null;
  const offset = (line: number, ch: number) =>
    model.getOffsetAt({ lineNumber: line + 1, column: ch + 1 });
  const markers = getDiagnostics(text, schema)
    // A {{variable}} is replaced by Go: what is said of it is not true.
    .filter((d) => {
      const a = offset(d.range.start.line, d.range.start.character);
      const b = offset(d.range.end.line, d.range.end.character);
      return !spans.some(([s, e]) => a < e && b > s);
    })
    .map((d) => ({
      severity: d.severity === 1 ? m.MarkerSeverity.Error : m.MarkerSeverity.Warning,
      message: d.message,
      startLineNumber: d.range.start.line + 1,
      startColumn: d.range.start.character + 1,
      endLineNumber: d.range.end.line + 1,
      endColumn: Math.max(d.range.end.character + 1, d.range.start.character + 2),
    }));
  m.editor.setModelMarkers(model, 'graphql', markers);
}
