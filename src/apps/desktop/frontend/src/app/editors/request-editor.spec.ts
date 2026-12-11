import { TestBed } from '@angular/core/testing';
import { RequestDraft } from '@bindings/apps/desktop';

import { backendFailure } from '../../testing/backend';
import { buttons, choose, click, find, render, settle, text, type } from '../../testing/render';
import { demoBackend, fixtures } from '../../testing/workspace';
import { AppSettings } from '../core/settings.store';
import { TabsStore } from '../core/tabs.store';
import { WorkspaceStore } from '../core/workspace.store';
import { Shell } from '../shell/shell';

/** The main window with "Create customer" open in the editor. */
async function openRequest(lang: 'en' | 'fr' = 'en') {
  const fixture = await render(Shell, { lang });
  await TestBed.inject(AppSettings).load();
  await TestBed.inject(WorkspaceStore).refresh();
  await TestBed.inject(TabsStore).open('request', 2);
  await settle(fixture);
  return fixture;
}

type Fixture = Awaited<ReturnType<typeof openRequest>>;

const input = (fixture: Fixture, selector: string) => find(fixture, selector) as HTMLInputElement;
const saved = (): RequestDraft => fixtures.requestView().draft;
const tab = (fixture: Fixture, name: string) => click(fixture, name, '[role="tab"]');

describe('RequestEditor', () => {
  it('shows the request: path, method, URL and headers', async () => {
    demoBackend();
    const fixture = await openRequest();

    expect(find(fixture, '.crumbs').textContent).toContain('customers');
    expect((find(fixture, 'app-request-editor select') as HTMLSelectElement).value).toBe('POST');
    expect(input(fixture, 'app-var-input.url input').value).toBe(
      '{{baseUrl}}/v1/customers?expand=cards',
    );
    expect(
      buttons(fixture, 'app-tab-bar [role="tab"] .name').map((t) => t.textContent?.trim()),
    ).toEqual(['Create customer']);
    expect(find(fixture, 'app-tab-bar .method').textContent?.trim()).toBe('POST');
    // Headers: one enabled set, one disabled, one ignored (struck through, no value field).
    // Headers: one undefined variable is used there, in red.
    await tab(fixture, 'Headers');
    expect(
      find(fixture, 'app-request-editor [role="tab"].active .count.bad').textContent?.trim(),
    ).toBe('1');
    expect(text(fixture)).toContain('Ignored');
  });

  it('edits the query parameters in step with the URL, like Postman', async () => {
    const backend = demoBackend();
    const fixture = await openRequest();
    const url = () => input(fixture, 'app-var-input.url input').value;
    const rows = () => [
      ...(fixture.nativeElement as HTMLElement).querySelectorAll<HTMLTableRowElement>(
        'app-query-params tbody tr',
      ),
    ];
    const cell = (row: number, label: string) =>
      rows()[row].querySelector<HTMLInputElement>(`input[aria-label="${label}"]`)!;

    // Params is the first tab: the URL's parameters, counted.
    expect(find(fixture, 'app-request-editor [role="tab"].active').textContent).toContain('Params');
    expect(find(fixture, 'app-request-editor [role="tab"].active .count').textContent?.trim()).toBe(
      '1',
    );
    expect(cell(0, 'Parameter').value).toBe('expand');
    expect(cell(0, 'Value').value).toBe('cards');

    // A row edits the URL.
    await type(fixture, cell(0, 'Value'), 'cards,owner');
    expect(url()).toBe('{{baseUrl}}/v1/customers?expand=cards,owner');
    await click(fixture, 'Add parameter');
    await type(fixture, cell(1, 'Parameter'), 'limit');
    await type(fixture, cell(1, 'Value'), '10');
    expect(url()).toBe('{{baseUrl}}/v1/customers?expand=cards,owner&limit=10');

    // Unchecked: out of the URL, still in the table, at its place.
    rows()[0].querySelector<HTMLInputElement>('input[type="checkbox"]')!.click();
    await settle(fixture);
    expect(url()).toBe('{{baseUrl}}/v1/customers?limit=10');
    expect(rows().map((r) => r.className)).toEqual(['disabled', '']);

    // The URL edits the rows; the unchecked one stays.
    await type(
      fixture,
      input(fixture, 'app-var-input.url input'),
      '{{baseUrl}}/v1/customers?limit=10&q=ada',
    );
    expect(rows().map((r) => cell(rows().indexOf(r), 'Parameter').value)).toEqual([
      'expand',
      'limit',
      'q',
    ]);

    await click(fixture, 'Save', 'app-request-editor button');
    const [[, draft]] = backend.argsOf('EditorService.SaveRequest') as [[number, RequestDraft]];
    expect(draft.url).toBe('{{baseUrl}}/v1/customers?limit=10&q=ada');
    expect(draft.disabledParams).toEqual([{ key: 'expand', value: 'cards,owner', at: 0 }]);
  });

  it('marks unsaved changes, and saves the draft with Ctrl+S', async () => {
    const backend = demoBackend();
    const fixture = await openRequest();
    const save = () =>
      buttons(fixture, 'app-request-editor .head-row button').find(
        (b) => b.textContent?.trim() === 'Save',
      );
    expect(save()).toBeUndefined(); // shown only with changes

    await type(fixture, input(fixture, 'app-var-input.url input'), '{{baseUrl}}/v2/customers');
    await choose(fixture, find(fixture, 'app-request-editor select') as HTMLSelectElement, 'PUT');
    expect(find(fixture, '.head-row .unsaved').textContent).toContain('Unsaved · Ctrl S');
    expect(save()).toBeDefined();
    expect(find(fixture, '.crumbs').textContent?.replace(/\s+/g, ' ').trim()).toBe(
      'Payments API›customers',
    );
    expect(find(fixture, 'app-tab-bar .close').classList).toContain('dirty');

    document.dispatchEvent(
      new KeyboardEvent('keydown', { key: 's', ctrlKey: true, bubbles: true }),
    );
    await settle(fixture);

    expect(backend.argsOf('EditorService.SaveRequest')).toEqual([
      [2, { ...saved(), method: 'PUT', url: '{{baseUrl}}/v2/customers' }],
    ]);
  });

  it('edits the headers in bulk, one per line', async () => {
    demoBackend();
    const fixture = await openRequest();
    await click(fixture, 'Headers', '[role="tab"]');

    await click(fixture, 'Bulk edit');
    const area = find(fixture, 'app-bulk-editor textarea') as HTMLTextAreaElement;
    await type(fixture, area, 'Accept: application/json\n// X-Debug: true');
    const tab = TestBed.inject(TabsStore).active()!.draft as RequestDraft;
    expect(tab.headers!.slice(0, 2)).toEqual([
      { key: 'Accept', value: 'application/json', enabled: true, ignore: false },
      { key: 'X-Debug', value: 'true', enabled: false, ignore: false },
    ]);
    // Rows that ignore an inherited header are not in the text, and stay.
    expect(tab.headers!.slice(2).every((h) => h.ignore)).toBe(true);
    expect(tab.headers!.length).toBeGreaterThan(2);
    await click(fixture, 'Key-value edit');
    expect(fixture.nativeElement.querySelector('app-bulk-editor')).toBeNull();
  });

  it('adds and removes headers and variables of the request', async () => {
    const backend = demoBackend();
    const fixture = await openRequest();
    await tab(fixture, 'Headers');

    await click(fixture, 'Add header');
    const names = () => [
      ...(fixture.nativeElement as HTMLElement).querySelectorAll<HTMLInputElement>(
        'app-merged-headers tr.local input.mono[aria-label="Header"]',
      ),
    ];
    await type(fixture, names().at(-1)!, 'X-Tenant');
    // X-Debug, a disabled local row, goes.
    const debugRow = names()
      .find((n) => n.value === 'X-Debug')!
      .closest('tr')!;
    (debugRow.querySelector('button[aria-label="Remove"]') as HTMLButtonElement).click();
    await settle(fixture);
    await tab(fixture, 'Variables');
    await click(fixture, 'Add variable');
    const varNames = [
      ...(fixture.nativeElement as HTMLElement).querySelectorAll<HTMLInputElement>(
        'app-merged-vars tr.local input.mono[aria-label="Variable"]',
      ),
    ];
    await type(fixture, varNames.at(-1)!, 'page');
    await click(fixture, 'Save', 'app-request-editor button');

    const [[, draft]] = backend.argsOf('EditorService.SaveRequest') as [[number, RequestDraft]];
    expect(draft.headers!.map((h) => h.key)).toEqual([
      'Idempotency-Key',
      'Accept-Encoding',
      'X-Tenant',
    ]);
    expect(draft.vars!.map((v) => v.key)).toEqual(['locale', 'page']);
  });

  it('formats the body for its type, and says when it cannot', async () => {
    demoBackend();
    const fixture = await openRequest();
    await tab(fixture, 'Body');
    const body = () => find(fixture, 'app-code-editor textarea') as HTMLTextAreaElement;

    await type(fixture, body(), '{"id":{{id}},"n":12345678901234567890,"tags":["a"]}');
    await click(fixture, 'Format');
    expect(body().value).toBe(
      '{\n  "id": {{id}},\n  "n": 12345678901234567890,\n  "tags": [\n    "a"\n  ]\n}',
    );

    await type(fixture, body(), '{"id": 1');
    await click(fixture, 'Format');
    expect(body().value).toBe('{"id": 1');
    expect(text(fixture)).toContain('Not valid JSON: nothing changed.');

    // Text has nothing to format.
    await click(fixture, 'Text', '[role="radio"]');
    expect(buttons(fixture, '.format-btn')).toEqual([]);
  });

  it('edits the body by type, keeping file fields for multipart', async () => {
    const backend = demoBackend().on('EditorService.ChooseFile', '/home/ada/avatar.png');
    const fixture = await openRequest();
    await tab(fixture, 'Body');

    const area = find(fixture, 'app-code-editor textarea') as HTMLTextAreaElement;
    expect(area.value).toContain('Ada Lovelace');
    await type(fixture, area, '{"name":"Grace"}');

    await click(fixture, 'Multipart', '[role="radio"]');
    await click(fixture, 'Add field');
    const last = <T extends HTMLElement>(selector: string) =>
      [...(fixture.nativeElement as HTMLElement).querySelectorAll<T>(selector)].at(-1)!;
    await choose(fixture, last<HTMLSelectElement>('app-body-fields select'), 'file');
    await type(
      fixture,
      last<HTMLInputElement>('app-body-fields input[aria-label="Field"]'),
      'avatar',
    );
    await click(fixture, 'Choose…', 'app-body-fields button');
    expect(backend.argsOf('EditorService.ChooseFile')).toEqual([['']]);
    await click(fixture, 'Save', 'app-request-editor button');

    const [[, draft]] = backend.argsOf('EditorService.SaveRequest') as [[number, RequestDraft]];
    expect(draft.bodyType).toBe('multipart');
    expect(draft.body).toBe('{"name":"Grace"}'); // kept for when JSON comes back
    expect(draft.bodyFields!.at(-1)).toEqual({
      key: 'avatar',
      file: true,
      value: '/home/ada/avatar.png',
      contentType: '',
      enabled: true,
    });
  });

  it('picks the file of a file body', async () => {
    const backend = demoBackend().on('EditorService.ChooseFile', '/data/export.bin');
    const fixture = await openRequest();
    await tab(fixture, 'Body');
    await click(fixture, 'File', '[role="radio"]');
    await click(fixture, 'Choose…');

    expect(input(fixture, '.file-row input').value).toBe('/data/export.bin');
    expect(backend.called('EditorService.SaveRequest')).toBe(false);
  });

  it('edits the script and the settings', async () => {
    const backend = demoBackend();
    const fixture = await openRequest();
    await tab(fixture, 'Scripts');
    const editor = () => find(fixture, 'app-code-editor textarea') as HTMLTextAreaElement;
    await type(fixture, editor(), "bru.setVar('id', uuid())");
    await click(fixture, 'After the response', '[role="radio"]');
    await type(fixture, editor(), 'console.log(res.status)');
    await tab(fixture, 'Settings');
    const checks = [
      ...(fixture.nativeElement as HTMLElement).querySelectorAll<HTMLInputElement>(
        '.settings input[type="checkbox"]',
      ),
    ];
    checks[0].click(); // encode URL off
    await settle(fixture);
    const numbers = [
      ...(fixture.nativeElement as HTMLElement).querySelectorAll<HTMLInputElement>(
        '.settings input[type="number"]',
      ),
    ];
    await type(fixture, numbers[1], '5000');
    await click(fixture, 'Save', 'app-request-editor button');

    const [[, draft]] = backend.argsOf('EditorService.SaveRequest') as [[number, RequestDraft]];
    expect(draft).toEqual({
      ...saved(),
      preScript: "bru.setVar('id', uuid())",
      postScript: 'console.log(res.status)',
      encodeUrl: false,
      timeoutMs: 5000,
    });
  });

  it('runs the pre-request script alone and shows what it did', async () => {
    const backend = demoBackend();
    backend.on('SendService.RunPreScript', {
      console: [
        { level: 'set', message: 'id = ORD-1', phase: 'pre' },
        { level: 'log', message: 'ready', phase: 'pre' },
      ],
      error: '',
      preview: {
        ...fixtures.requestPreview(),
        method: 'POST',
        url: 'https://api.test/orders',
        body: '{"id":"ORD-1"}',
      },
    });
    const fixture = await openRequest();
    await tab(fixture, 'Scripts');
    const runButton = () => find(fixture, 'app-request-editor .run-pre') as HTMLButtonElement;
    expect(runButton().disabled).toBe(true); // nothing to run yet
    await type(
      fixture,
      find(fixture, 'app-code-editor textarea') as HTMLTextAreaElement,
      "bru.setVar('id', 'ORD-1')",
    );
    runButton().click();
    await settle(fixture);

    const [[ws, id, draft]] = backend.argsOf('SendService.RunPreScript') as [
      [number, number, RequestDraft],
    ];
    expect([ws, id > 0, draft.preScript]).toEqual([1, true, "bru.setVar('id', 'ORD-1')"]);
    // The result shows in the response panel, which has the room.
    expect(find(fixture, 'app-response-panel .summary').textContent).toContain(
      'Pre-request script run',
    );
    expect(find(fixture, '.pre-request').textContent?.trim()).toBe('POST https://api.test/orders');
    expect(find(fixture, '.pre-body').textContent).toBe('{"id":"ORD-1"}');
    expect(
      buttons(fixture, 'app-response-panel .console .message').map((m) => m.textContent),
    ).toEqual(['id = ORD-1', 'ready']);
    expect(backend.called('SendService.SendRequest')).toBe(false);

    await click(fixture, 'Close', 'app-response-panel button');
    expect(buttons(fixture, '.pre-request').length).toBe(0);
  });

  it('shows the code Go refuses a save with, and reverts', async () => {
    demoBackend().on('EditorService.SaveRequest', () => {
      throw backendFailure('INVALID_METHOD', { method: 'GET X' });
    });
    const fixture = await openRequest('fr');
    await type(fixture, input(fixture, 'app-var-input.url input'), 'x');
    await click(fixture, 'Enregistrer', 'app-request-editor button');

    expect(find(fixture, 'app-request-editor [role="alert"]').textContent).toContain(
      '« GET X » n’est pas une méthode HTTP valide.',
    );
    await click(fixture, 'Annuler les modifications');
    expect(input(fixture, 'app-var-input.url input').value).toBe(saved().url);
  });
});

describe('Pasting a curl command', () => {
  const paste = (el: HTMLElement, text: string) => {
    const event = new Event('paste', { bubbles: true, cancelable: true }) as ClipboardEvent;
    Object.defineProperty(event, 'clipboardData', { value: { getData: () => text } });
    el.dispatchEvent(event);
    return event;
  };

  it('replaces the request, keeps variables and script, and undoes', async () => {
    const parsed = {
      draft: {
        ...saved(),
        method: 'PUT',
        url: 'https://api.test/x?page=1&size=50',
        headers: [{ key: 'Accept', value: 'application/json', enabled: true, ignore: false }],
        bodyType: 'json',
        vars: [],
        postScript: '',
      },
      ignored: ['-k', '--cert'],
    };
    const backend = demoBackend().on('ImportService.ParseCurl', parsed);
    const fixture = await openRequest();
    const event = paste(
      find(fixture, 'app-var-input.url input'),
      "curl -k -X PUT 'https://api.test/x'",
    );
    await settle(fixture);

    expect(event.defaultPrevented).toBe(true);
    expect(backend.argsOf('ImportService.ParseCurl')).toEqual([
      ["curl -k -X PUT 'https://api.test/x'"],
    ]);
    const tab = () => TestBed.inject(TabsStore).active()!.draft as RequestDraft;
    expect(tab().method).toBe('PUT');
    expect(tab().vars).toEqual(saved().vars);
    expect(tab().postScript).toBe(saved().postScript);
    const toast = find(fixture, '.toast').textContent!.replace(/\s+/g, ' ');
    expect(toast).toContain('✓ cURL command imported');
    expect(toast).toContain('PUT, URL with 2 parameters, 1 header, body JSON. Not saved yet.');
    expect(toast).toContain('Ignored, no equivalent in Otter: -k, --cert');

    await click(fixture, 'Undo', '.toast button');
    expect(tab()).toEqual(saved());
  });

  it('leaves any other paste alone, and tells a bad command', async () => {
    const backend = demoBackend().on('ImportService.ParseCurl', () => {
      throw backendFailure('CURL_INVALID', { reason: 'quote' });
    });
    const fixture = await openRequest();
    const url = find(fixture, 'app-var-input.url input');
    expect(paste(url, 'https://api.test/plain').defaultPrevented).toBe(false);
    expect(backend.called('ImportService.ParseCurl')).toBe(false);

    paste(url, "curl 'https://broken");
    await settle(fixture);
    expect(find(fixture, '.toast').textContent).toContain('This curl command could not be read.');
  });
});
