import { ChangeDetectionStrategy, Component, computed, input, signal } from '@angular/core';
import { TranslocoDirective } from '@jsverse/transloco';

interface TypeRef {
  kind: string;
  name: string | null;
  ofType: TypeRef | null;
}
interface Arg {
  name: string;
  type: TypeRef;
  description?: string | null;
}
interface Field {
  name: string;
  description?: string | null;
  args?: Arg[];
  type: TypeRef;
  isDeprecated?: boolean;
}
interface FullType {
  kind: string;
  name: string;
  description?: string | null;
  fields?: Field[] | null;
  inputFields?: Arg[] | null;
  enumValues?: { name: string; description?: string | null }[] | null;
}
interface Schema {
  queryType?: { name: string } | null;
  mutationType?: { name: string } | null;
  subscriptionType?: { name: string } | null;
  types: FullType[];
}

/** A row of the explorer: a field (with arguments) or an enum value. */
export interface ExplorerRow {
  name: string;
  signature: string;
  description: string;
  /** The named type it leads to, to open. */
  target: string | null;
  deprecated: boolean;
}

/** `[User!]!` from a type reference. */
export function typeName(t: TypeRef | null): string {
  if (!t) {
    return '';
  }
  if (t.kind === 'NON_NULL') {
    return typeName(t.ofType) + '!';
  }
  if (t.kind === 'LIST') {
    return '[' + typeName(t.ofType) + ']';
  }
  return t.name ?? '';
}

function named(t: TypeRef | null): string | null {
  return !t ? null : (t.name ?? named(t.ofType));
}

/** Reads an introspection answer; null if it is not one. */
export function readSchema(json: string | null): Schema | null {
  if (!json) {
    return null;
  }
  try {
    const answer = JSON.parse(json) as { data?: { __schema?: Schema }; __schema?: Schema };
    return answer.data?.__schema ?? answer.__schema ?? null;
  } catch {
    return null;
  }
}

/** The rows of a type: its fields, input fields or enum values. */
export function rowsOf(type: FullType | undefined): ExplorerRow[] {
  if (!type) {
    return [];
  }
  const fields: Field[] = type.fields ?? (type.inputFields ?? []).map((a) => ({ ...a, args: [] }));
  const rows: ExplorerRow[] = fields.map((f) => {
    const args = f.args?.length
      ? '(' + f.args.map((a) => `${a.name}: ${typeName(a.type)}`).join(', ') + ')'
      : '';
    return {
      name: f.name,
      signature: `${f.name}${args}: ${typeName(f.type)}`,
      description: f.description ?? '',
      target: named(f.type),
      deprecated: !!f.isDeprecated,
    };
  });
  for (const v of type.enumValues ?? []) {
    rows.push({
      name: v.name,
      signature: v.name,
      description: v.description ?? '',
      target: null,
      deprecated: false,
    });
  }
  return rows;
}

/**
 * The schema of a GraphQL request, to browse: the root types (query,
 * mutation, subscription), then any type a field leads to.
 */
@Component({
  selector: 'app-graphql-explorer',
  imports: [TranslocoDirective],
  template: `
    <ng-container *transloco="let t">
      @if (schema(); as s) {
        <nav class="crumbs" [attr.aria-label]="t('graphql.explorer')">
          <button type="button" class="link" (click)="path.set([])">{{ t('graphql.root') }}</button>
          @for (p of path(); track $index) {
            <span class="sep">›</span>
            <button type="button" class="link" (click)="path.set(path().slice(0, $index + 1))">
              {{ p }}
            </button>
          }
        </nav>
        <input
          class="input filter"
          [value]="filter()"
          [placeholder]="t('graphql.filter')"
          [attr.aria-label]="t('graphql.filter')"
          (input)="filter.set($any($event.target).value)"
        />
        @if (current(); as type) {
          @if (type.description) {
            <p class="desc">{{ type.description }}</p>
          }
        }
        <ul class="rows">
          @for (r of rows(); track r.name) {
            <li [class.deprecated]="r.deprecated">
              @if (r.target && types().has(r.target)) {
                <button type="button" class="row" (click)="open(r.target)">
                  <code>{{ r.signature }}</code>
                </button>
              } @else {
                <code class="row">{{ r.signature }}</code>
              }
              @if (r.description) {
                <small>{{ r.description }}</small>
              }
            </li>
          } @empty {
            <li class="none">{{ t('graphql.noMatch') }}</li>
          }
        </ul>
      } @else {
        <p class="none">{{ t('graphql.noSchema') }}</p>
      }
    </ng-container>
  `,
  styles: `
    :host {
      display: flex;
      flex-direction: column;
      gap: var(--space-2);
      min-height: 0;
      font-size: var(--text-sm);
    }
    .crumbs {
      display: flex;
      flex-wrap: wrap;
      gap: var(--space-1);
      align-items: center;
    }
    .link {
      padding: 0;
      border: 0;
      background: none;
      color: var(--color-accent);
      cursor: pointer;
      font: inherit;
    }
    .sep,
    .desc,
    small,
    .none {
      color: var(--color-text-muted);
    }
    .desc {
      margin: 0;
    }
    .rows {
      flex: 1;
      min-height: 0;
      margin: 0;
      padding: 0;
      overflow: auto;
      list-style: none;
    }
    li {
      display: flex;
      flex-direction: column;
      padding: 3px 0;
      border-bottom: 1px solid var(--color-border);
    }
    .row {
      padding: 0;
      border: 0;
      background: none;
      text-align: left;
      font: inherit;
      overflow-wrap: anywhere;
    }
    button.row {
      cursor: pointer;
      color: var(--color-accent);
    }
    .deprecated code {
      text-decoration: line-through;
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class GraphqlExplorer {
  /** The introspection answer. */
  readonly source = input<string | null>(null);
  protected readonly path = signal<string[]>([]);
  protected readonly filter = signal('');
  protected readonly schema = computed(() => readSchema(this.source()));
  protected readonly types = computed(
    () => new Map((this.schema()?.types ?? []).map((t) => [t.name, t])),
  );
  protected readonly current = computed(() => {
    const p = this.path();
    return p.length ? this.types().get(p[p.length - 1]) : undefined;
  });
  protected readonly rows = computed(() => {
    const s = this.schema();
    if (!s) {
      return [];
    }
    let rows: ExplorerRow[];
    if (this.path().length) {
      rows = rowsOf(this.current());
    } else {
      rows = (
        [
          ['query', s.queryType?.name],
          ['mutation', s.mutationType?.name],
          ['subscription', s.subscriptionType?.name],
        ] as const
      )
        .filter(([, name]) => !!name)
        .map(([kind, name]) => ({
          name: kind,
          signature: `${kind}: ${name}`,
          description: this.types().get(name!)?.description ?? '',
          target: name!,
          deprecated: false,
        }));
    }
    const f = this.filter().trim().toLowerCase();
    return f ? rows.filter((r) => r.signature.toLowerCase().includes(f)) : rows;
  });

  protected open(type: string): void {
    this.path.update((p) => [...p, type]);
    this.filter.set('');
  }
}
