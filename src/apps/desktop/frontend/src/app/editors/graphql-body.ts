import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { TranslocoDirective, TranslocoService } from '@jsverse/transloco';
import { GraphQLSchemaView, RequestDraft, SendService } from '@bindings/apps/desktop';
import { System } from '@wailsio/runtime';

import { CodeEditor } from '../code-editor/code-editor';
import { BackendError, backendError } from '../core/backend-error';
import { errorKey } from '../core/error-key';
import { formatDateTime } from '../core/format';
import { formatJson } from '../core/json-format';
import { VarMap } from '../core/preview.store';
import { WorkspaceStore } from '../core/workspace.store';
import { GraphqlExplorer } from './graphql-explorer';

/**
 * A GraphQL body: the query (completed and checked with the schema fetched
 * by introspection), its variables (JSON), and the schema to browse.
 */
@Component({
  selector: 'app-graphql-body',
  imports: [TranslocoDirective, CodeEditor, GraphqlExplorer],
  template: `
    <ng-container *transloco="let t">
      <div class="gql-bar">
        <button type="button" class="btn small" [disabled]="fetching()" (click)="fetch()">
          {{
            t(
              fetching()
                ? 'graphql.fetching'
                : schema()?.schema
                  ? 'graphql.refetch'
                  : 'graphql.fetch'
            )
          }}
        </button>
        @if (error(); as err) {
          <span class="gql-error" role="alert">{{ t(errorKey(err.code), err.params ?? {}) }}</span>
        } @else if (schema()?.fetchedAt) {
          <span class="note">{{
            t('graphql.fetchedAt', { when: when(schema()!.fetchedAt) })
          }}</span>
        } @else {
          <span class="note">{{ t('graphql.noSchemaYet') }}</span>
        }
        @if (formatFailed()) {
          <span class="gql-error" role="status">{{ t('graphql.formatFailed') }}</span>
        }
        <span class="spacer"></span>
        <button
          type="button"
          class="btn small"
          [attr.title]="t('editor.formatShortcut', { key: mod + ' B' })"
          (click)="format()"
        >
          {{ t('editor.format') }}
        </button>
        <button
          type="button"
          class="btn small"
          [class.active]="explorerOpen()"
          [attr.aria-pressed]="explorerOpen()"
          [disabled]="!schema()?.schema"
          (click)="explorerOpen.set(!explorerOpen())"
        >
          {{ t('graphql.explorer') }}
        </button>
      </div>
      <div class="gql" [class.with-explorer]="explorerOpen() && !!schema()?.schema">
        <div class="gql-col">
          <span class="col-label">{{ t('graphql.query') }}</span>
          <app-code-editor
            #query
            class="code"
            language="graphql"
            [value]="draft().body"
            [vars]="vars()"
            [graphqlSchema]="schema()?.schema || null"
            [label]="t('graphql.query')"
            (valueChange)="change.emit({ body: $event }); formatFailed.set(false)"
            (formatRequested)="format()"
          />
        </div>
        <div class="gql-col">
          <span class="col-label">{{ t('graphql.variables') }}</span>
          <app-code-editor
            #variables
            class="code"
            language="json"
            check="json"
            [value]="draft().graphqlVariables"
            [vars]="vars()"
            [label]="t('graphql.variables')"
            (valueChange)="change.emit({ graphqlVariables: $event }); formatFailed.set(false)"
            (formatRequested)="format()"
          />
        </div>
        @if (explorerOpen() && schema()?.schema) {
          <app-graphql-explorer class="explorer" [source]="schema()!.schema" />
        }
      </div>
    </ng-container>
  `,
  styles: `
    :host {
      display: flex;
      flex: 1;
      flex-direction: column;
      gap: var(--space-2);
      min-height: 0;
      container-type: inline-size;
    }
    .gql-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      font-size: var(--text-sm);
    }
    .spacer {
      flex: 1;
    }
    .note {
      color: var(--color-text-muted);
    }
    .gql-error {
      color: var(--color-danger);
    }
    .btn.active {
      border-color: var(--color-accent);
      color: var(--color-accent);
    }
    .gql {
      display: grid;
      flex: 1;
      grid-template-columns: minmax(0, 3fr) minmax(0, 2fr);
      gap: var(--space-3);
      min-height: 0;
    }
    .gql.with-explorer {
      grid-template-columns: minmax(0, 3fr) minmax(0, 2fr) minmax(200px, 2fr);
    }
    .gql-col {
      display: flex;
      flex-direction: column;
      gap: var(--space-1);
      min-width: 0;
      min-height: 0;
    }
    .col-label {
      font-size: var(--text-xs);
      font-weight: 600;
      color: var(--color-text-muted);
      text-transform: uppercase;
      letter-spacing: 0.04em;
    }
    .code {
      flex: 1;
      min-height: 80px;
    }
    .explorer {
      padding-left: var(--space-3);
      border-left: 1px solid var(--color-border);
    }
    /* Narrow: the query above, variables and schema below. */
    @container (max-width: 640px) {
      .gql,
      .gql.with-explorer {
        grid-template-columns: minmax(0, 1fr);
        grid-auto-rows: minmax(80px, 1fr);
      }
      .explorer {
        padding-left: 0;
        border-left: 0;
      }
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class GraphqlBody {
  readonly draft = input.required<RequestDraft>();
  /** The request (negative: not saved yet): its schema is cached by Go. */
  readonly requestId = input.required<number>();
  readonly vars = input<VarMap | null>(null);
  readonly change = output<Partial<RequestDraft>>();

  private readonly workspaces = inject(WorkspaceStore);
  private readonly transloco = inject(TranslocoService);
  private readonly query = viewChild<CodeEditor>('query');
  private readonly variables = viewChild<CodeEditor>('variables');
  protected readonly mod = System.IsMac() ? '⌘' : 'Ctrl';

  private readonly schemas = signal<ReadonlyMap<number, GraphQLSchemaView>>(new Map());
  protected readonly schema = computed(() => this.schemas().get(this.requestId()) ?? null);
  protected readonly fetching = signal(false);
  protected readonly error = signal<BackendError | null>(null);
  protected readonly explorerOpen = signal(false);
  protected readonly formatFailed = signal(false);

  constructor() {
    effect(() => {
      const id = this.requestId();
      untracked(() => {
        this.error.set(null);
        if (id > 0 && !this.schemas().has(id)) {
          SendService.GetGraphQLSchema(id).then(
            (v) => this.keep(id, v),
            () => undefined,
          );
        }
      });
    });
  }

  private keep(id: number, v: GraphQLSchemaView): void {
    this.schemas.update((m) => new Map(m).set(id, v));
  }

  /** Asks the server for its schema, the request sent as it is (headers, auth). */
  protected async fetch(): Promise<void> {
    const id = this.requestId();
    this.fetching.set(true);
    this.error.set(null);
    try {
      this.keep(
        id,
        await SendService.FetchGraphQLSchema(this.workspaces.currentId(), id, this.draft()),
      );
    } catch (err) {
      this.error.set(backendError(err));
    } finally {
      this.fetching.set(false);
    }
  }

  /**
   * Indents the query (graphql-js) and the variables (JSON). A query with
   * comments or {{variables}} is left as it is: printing would lose them.
   */
  protected async format(): Promise<void> {
    const d = this.draft();
    let failed = false;
    if (d.body.trim()) {
      if (/#|\{\{/.test(d.body)) {
        failed = true;
      } else {
        const { parse, print } = await import('graphql');
        try {
          const pretty = print(parse(d.body));
          if (pretty !== d.body && !this.query()?.replaceAll(pretty)) {
            this.change.emit({ body: pretty });
          }
        } catch {
          failed = true;
        }
      }
    }
    if (d.graphqlVariables.trim()) {
      const pretty = formatJson(d.graphqlVariables);
      if (pretty === null) {
        failed = true;
      } else if (pretty !== d.graphqlVariables && !this.variables()?.replaceAll(pretty)) {
        this.change.emit({ graphqlVariables: pretty });
      }
    }
    this.formatFailed.set(failed);
  }

  protected when(at: number): string {
    return formatDateTime(at, this.transloco.getActiveLang());
  }

  protected errorKey(code: string): string {
    return errorKey(this.transloco, code);
  }
}
