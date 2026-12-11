import { TestBed } from '@angular/core/testing';
import { RequestDraft } from '@bindings/apps/desktop';

import { backendFailure } from '../../testing/backend';
import { buttons, click, find, render, settle, text } from '../../testing/render';
import { demoBackend, fixtures } from '../../testing/workspace';
import { AppSettings } from '../core/settings.store';
import { WorkspaceStore } from '../core/workspace.store';
import { TabsStore } from '../core/tabs.store';
import { Shell } from '../shell/shell';
import { rowsOf, typeName } from './graphql-explorer';

interface Ref {
  kind: string;
  name: string | null;
  ofType: Ref | null;
}
const named = (name: string, kind = 'OBJECT'): Ref => ({ kind, name, ofType: null });
const nonNull = (t: Ref): Ref => ({ kind: 'NON_NULL', name: null, ofType: t });
const list = (t: Ref): Ref => ({ kind: 'LIST', name: null, ofType: t });

const introspection = JSON.stringify({
  data: {
    __schema: {
      queryType: { name: 'Query' },
      mutationType: null,
      subscriptionType: null,
      types: [
        {
          kind: 'OBJECT',
          name: 'Query',
          description: null,
          fields: [
            {
              name: 'user',
              description: 'A user by id',
              args: [{ name: 'id', type: nonNull(named('ID', 'SCALAR')) }],
              type: named('User'),
              isDeprecated: false,
            },
          ],
        },
        {
          kind: 'OBJECT',
          name: 'User',
          description: 'Someone',
          fields: [
            {
              name: 'name',
              args: [],
              type: nonNull(named('String', 'SCALAR')),
              isDeprecated: false,
            },
            {
              name: 'tags',
              args: [],
              type: list(nonNull(named('String', 'SCALAR'))),
              isDeprecated: true,
            },
          ],
        },
      ],
    },
  },
});

/** The demo request, its body turned to GraphQL in the editor. */
async function openGraphQL(extra: Partial<RequestDraft> = {}) {
  const fixture = await render(Shell);
  await TestBed.inject(AppSettings).load();
  await TestBed.inject(WorkspaceStore).refresh();
  const tabs = TestBed.inject(TabsStore);
  await tabs.open('request', 2);
  await settle(fixture);
  await click(fixture, 'Body', '[role="tab"]');
  await click(fixture, 'GraphQL', '.body-types [role="radio"]');
  tabs.edit<RequestDraft>('request:2', (d) => ({ ...d, ...extra }));
  await settle(fixture);
  return { fixture, draft: () => tabs.active()!.draft as RequestDraft };
}

describe('GraphQL body', () => {
  it('fetches the schema as the request is sent, and browses it', async () => {
    const backend = demoBackend()
      .on('SendService.GetGraphQLSchema', { fetchedAt: 0, schema: '' })
      .on('SendService.FetchGraphQLSchema', {
        fetchedAt: Date.UTC(2026, 11, 11, 10),
        schema: introspection,
      });
    const { fixture, draft } = await openGraphQL({ body: '{ user(id: 1) { name } }' });
    expect(text(fixture)).toContain('No schema yet');
    expect((find(fixture, 'button[aria-pressed]') as HTMLButtonElement).disabled).toBe(true);

    await click(fixture, 'Fetch the schema');
    expect(backend.argsOf('SendService.FetchGraphQLSchema')).toEqual([[1, 2, draft()]]);
    expect(draft()).toMatchObject({ method: 'POST', bodyType: 'graphql' });
    expect(text(fixture)).toContain('Schema fetched');

    await click(fixture, 'Schema', 'button[aria-pressed]');
    expect(text(fixture)).toContain('query: Query');
    await click(fixture, 'query: Query', 'app-graphql-explorer button');
    expect(text(fixture)).toContain('user(id: ID!): User');
    await click(fixture, 'user(id: ID!): User', 'app-graphql-explorer button');
    expect(text(fixture)).toContain('name: String!');
    expect(text(fixture)).toContain('Someone');
  });

  it('says why a schema could not be fetched', async () => {
    demoBackend()
      .on('SendService.GetGraphQLSchema', { fetchedAt: 0, schema: '' })
      .on('SendService.FetchGraphQLSchema', () => {
        throw backendFailure('GRAPHQL_INTROSPECTION_FAILED', { status: '401' });
      });
    const { fixture } = await openGraphQL();
    await click(fixture, 'Fetch the schema');
    expect(text(fixture)).toContain('introspection query with a schema (HTTP 401)');
  });

  it('formats the query and its variables, not a query it would change', async () => {
    demoBackend().on('SendService.GetGraphQLSchema', { fetchedAt: 0, schema: '' });
    const { fixture, draft } = await openGraphQL({
      body: 'query { user(id: 1) { name } }',
      graphqlVariables: '{"a":1}',
    });
    await click(fixture, 'Format', 'app-graphql-body button');
    expect(draft()).toMatchObject({
      body: '{\n  user(id: 1) {\n    name\n  }\n}',
      graphqlVariables: '{\n  "a": 1\n}',
    });

    TestBed.inject(TabsStore).edit<RequestDraft>('request:2', (d) => ({
      ...d,
      body: '# get it\n{ a }',
    }));
    await settle(fixture);
    await click(fixture, 'Format', 'app-graphql-body button');
    expect(text(fixture)).toContain('Not formatted');
    expect(draft().body).toBe('# get it\n{ a }');
    expect(buttons(fixture, 'app-graphql-body textarea').length).toBe(2);
  });
});

describe('GraphQL explorer', () => {
  it('writes types and rows', () => {
    expect(typeName(nonNull(list(nonNull(named('User')))))).toBe('[User!]!');
    const rows = rowsOf({
      kind: 'ENUM',
      name: 'Role',
      enumValues: [{ name: 'ADMIN', description: 'All rights' }],
    });
    expect(rows).toEqual([
      {
        name: 'ADMIN',
        signature: 'ADMIN',
        description: 'All rights',
        target: null,
        deprecated: false,
      },
    ]);
  });
});
