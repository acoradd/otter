import { TestBed } from '@angular/core/testing';
import { RequestDraft, ResponseView } from '@bindings/apps/desktop';

import { backendFailure } from '../../testing/backend';
import { buttons, click, find, render, settle, text, type } from '../../testing/render';
import { demoBackend, fixtures } from '../../testing/workspace';
import { AppSettings } from '../core/settings.store';
import { TabsStore } from '../core/tabs.store';
import { WorkspaceStore } from '../core/workspace.store';
import { Shell } from '../shell/shell';

async function openRequest(lang: 'en' | 'fr' = 'en') {
  const fixture = await render(Shell, { lang });
  await TestBed.inject(AppSettings).load();
  await TestBed.inject(WorkspaceStore).refresh();
  await TestBed.inject(TabsStore).open('request', 2);
  await settle(fixture);
  return fixture;
}

type Fixture = Awaited<ReturnType<typeof openRequest>>;
const panel = (fixture: Fixture) => find(fixture, 'app-response-panel');
const ctrlEnter = async (fixture: Fixture) => {
  document.dispatchEvent(
    new KeyboardEvent('keydown', { key: 'Enter', ctrlKey: true, bubbles: true }),
  );
  await settle(fixture);
};

describe('Sending', () => {
  it('sends the draft as it is, and shows the response', async () => {
    const backend = demoBackend().on('SendService.SendRequest', fixtures.responseView());
    const fixture = await openRequest();
    expect(panel(fixture).textContent).toContain('No response yet');
    expect(panel(fixture).textContent).toContain('Ctrl ↵ to send');

    await click(fixture, 'Send', 'app-request-editor .send');

    const [[id, draft]] = backend.argsOf('SendService.SendRequest') as [[number, RequestDraft]];
    expect(id).toBe(2);
    expect(draft.url).toBe(fixtures.requestView().draft.url);
    const summary = find(fixture, 'app-response-panel .summary').textContent!.replace(/\s+/g, ' ');
    expect(summary).toContain('201 Created');
    expect(summary).toContain('42 ms');
    expect(summary).toContain('75 B');
    expect(summary).toContain('✓ Script: customerId updated');
    // JSON is shown indented; Raw shows it as it came.
    const body = () =>
      (find(fixture, 'app-response-panel app-code-editor textarea') as HTMLTextAreaElement).value;
    expect(body()).toContain('\n  "name": "Ada Lovelace"');
    await click(fixture, 'Raw', 'app-response-panel .seg button');
    expect(body()).toBe(fixtures.responseView().body);
  });

  it('previews an HTML body in a sandbox: badges for what the page holds, nothing allowed at first', async () => {
    const html =
      '<html><head><meta http-equiv="Content-Security-Policy" content="img-src \'self\'"></head>' +
      '<body><p>Hi</p><img src="/x.png"><script>alert(1)</script></body></html>';
    demoBackend().on('SendService.SendRequest', {
      ...fixtures.responseView(),
      contentType: 'text/html',
      body: html,
    });
    const fixture = await openRequest();
    await click(fixture, 'Send', 'app-request-editor .send');

    await click(fixture, 'Preview', 'app-response-panel .seg button');
    const frame = () => find(fixture, 'app-response-panel iframe') as HTMLIFrameElement;
    const badges = () =>
      buttons(fixture, 'app-response-panel .toggle').map(
        (b) =>
          `${b.textContent?.trim()}${b.getAttribute('aria-pressed') === 'true' ? ' (on)' : ''}`,
      );
    expect(badges()).toEqual(['JavaScript (1)', '1 stylesheet or image', 'Page policy: adapted']);
    expect(frame().getAttribute('sandbox')).toBe('');
    expect(frame().srcdoc).toContain("script-src 'none'");
    expect(frame().srcdoc).toContain('img-src data:;');
    expect(frame().srcdoc).toContain('<p>Hi</p>');
    const origin = new URL(fixtures.responseView().url).origin;
    expect(frame().srcdoc).toContain(`img-src ${origin}`); // the page's 'self', adapted

    await click(fixture, 'JavaScript', 'app-response-panel .toggle');
    expect(frame().getAttribute('sandbox')).toBe('allow-scripts');
    expect(frame().srcdoc).toContain("script-src 'unsafe-inline'");
    await click(fixture, 'stylesheet', 'app-response-panel .toggle');
    expect(frame().srcdoc).toContain('img-src data: http: https:');
    expect(badges()).toEqual([
      'JavaScript (1) (on)',
      '1 stylesheet or image (on)',
      'Page policy: adapted',
    ]);

    // The page's policy: as written, then ignored.
    await click(fixture, 'Page policy', 'app-response-panel .toggle');
    expect(frame().srcdoc).toContain("img-src 'self'");
    await click(fixture, 'Page policy', 'app-response-panel .toggle');
    expect(frame().srcdoc).not.toContain("'self'");
    expect(frame().srcdoc).toContain("default-src 'none'"); // Otter's always

    await click(fixture, 'Raw', 'app-response-panel .seg button');
    expect(fixture.nativeElement.querySelector('app-response-panel iframe')).toBeNull();
  });

  it('shows no badge for a page with nothing to allow', async () => {
    demoBackend().on('SendService.SendRequest', {
      ...fixtures.responseView(),
      contentType: 'text/html',
      body: '<p>Just text</p>',
    });
    const fixture = await openRequest();
    await click(fixture, 'Send', 'app-request-editor .send');
    await click(fixture, 'Preview', 'app-response-panel .seg button');
    expect(buttons(fixture, 'app-response-panel .toggle')).toEqual([]);
  });

  it('indents an HTML body, and shows it raw on demand', async () => {
    const html = '<html><head><title>Otter</title></head><body><p>Hi</p></body></html>';
    demoBackend().on('SendService.SendRequest', {
      ...fixtures.responseView(),
      contentType: 'text/html',
      body: html,
    });
    const fixture = await openRequest();
    await click(fixture, 'Send', 'app-request-editor .send');

    const body = () =>
      (find(fixture, 'app-response-panel app-code-editor textarea') as HTMLTextAreaElement).value;
    expect(body()).toBe(
      [
        '<html>',
        '  <head>',
        '    <title>Otter</title>',
        '  </head>',
        '  <body>',
        '    <p>Hi</p>',
        '  </body>',
        '</html>',
      ].join('\n'),
    );
    await click(fixture, 'Raw', 'app-response-panel .seg button');
    expect(body()).toBe(html);
  });

  it('recognizes HTML in the content when the Content-Type does not say', async () => {
    const html = '<div><p>Hi</p></div>';
    demoBackend().on('SendService.SendRequest', {
      ...fixtures.responseView(),
      contentType: 'text/plain',
      body: html,
    });
    const fixture = await openRequest('fr');
    await click(fixture, 'Envoyer', 'app-request-editor .send');

    expect(
      (find(fixture, 'app-response-panel app-code-editor textarea') as HTMLTextAreaElement).value,
    ).toBe('<div>\n  <p>Hi</p>\n</div>');
    expect(panel(fixture).textContent).toContain('HTML, reconnu dans le contenu');
  });

  it('shows what the post-request script logged and set', async () => {
    demoBackend().on('SendService.SendRequest', {
      ...fixtures.responseView(),
      console: [
        { level: 'set', message: 'customerId = cus_42' },
        { level: 'log', message: '201 {"id":"cus_42"}' },
        { level: 'error', message: 'TypeError: x is undefined' },
      ],
      scriptError: 'SCRIPT_ERROR',
    });
    const fixture = await openRequest();
    await click(fixture, 'Send', 'app-request-editor .send');

    const tab = find(fixture, 'app-response-panel [role="tab"] .count.bad');
    expect(tab.textContent?.trim()).toBe('!');
    await click(fixture, 'Console', 'app-response-panel [role="tab"]');
    const lines = [...(fixture.nativeElement as HTMLElement).querySelectorAll('.console li')].map(
      (l) => [
        ['set', 'log', 'error'].find((c) => l.classList.contains(c)),
        [...l.querySelectorAll('span')].map((x) => x.textContent?.trim()).join(' '),
      ],
    );
    expect(lines).toEqual([
      ['set', 'variable customerId = cus_42'],
      ['log', '201 {"id":"cus_42"}'],
      ['error', 'TypeError: x is undefined'],
    ]);
    expect(find(fixture, 'app-response-panel [role="alert"]').textContent).toContain(
      'The post-request script failed',
    );
  });

  it('has no Console tab without a script', async () => {
    demoBackend().on('SendService.SendRequest', {
      ...fixtures.responseView(),
      console: [],
      scriptError: '',
    });
    const fixture = await openRequest();
    await click(fixture, 'Send', 'app-request-editor .send');
    expect(text(fixture)).not.toContain('Console');
  });

  it('sends with Ctrl+Enter, and cancels while it runs', async () => {
    let answer!: (v: ResponseView) => void;
    const backend = demoBackend().on(
      'SendService.SendRequest',
      () => new Promise((resolve) => (answer = resolve)),
    );
    const fixture = await openRequest();

    await ctrlEnter(fixture);
    expect(backend.called('SendService.SendRequest')).toBe(true);
    expect(panel(fixture).textContent).toContain('Sending…');
    await click(fixture, 'Cancel', 'app-request-editor .send');
    expect(backend.argsOf('SendService.CancelRequest')).toEqual([[2]]);

    await ctrlEnter(fixture); // already sending: ignored
    expect(backend.argsOf('SendService.SendRequest')).toHaveLength(1);
    answer(fixtures.responseView());
    await settle(fixture);
    expect(panel(fixture).textContent).toContain('201 Created');
  });

  it('shows why a send failed, in words', async () => {
    demoBackend().on('SendService.SendRequest', () => {
      throw backendFailure('HOST_NOT_FOUND', { host: 'dev.payments.test' });
    });
    const fixture = await openRequest('fr');
    await click(fixture, 'Envoyer', 'app-request-editor .send');
    expect(find(fixture, 'app-response-panel [role="alert"]').textContent).toContain(
      'L’hôte dev.payments.test est introuvable (DNS).',
    );
  });

  it('lists headers, what was sent (secrets masked) and redirects', async () => {
    const view = fixtures.responseView();
    view.redirects = [
      { status: 302, url: 'https://dev.payments.test/old', location: '/v1/customers' },
    ];
    view.sentHeaders = [...(view.sentHeaders ?? []), { key: 'Authorization', value: '••••••' }];
    demoBackend().on('SendService.SendRequest', view);
    const fixture = await openRequest();
    await click(fixture, 'Send', 'app-request-editor .send');

    await click(fixture, 'Headers', 'app-response-panel [role="tab"]');
    expect(text(fixture)).toContain('X-Request-Id');
    await click(fixture, 'Request sent', 'app-response-panel [role="tab"]');
    expect(text(fixture)).toContain('POST https://dev.payments.test/v1/customers?expand=cards');
    expect(text(fixture)).not.toContain('dev-4f9a2c');
    await click(fixture, 'Redirects', 'app-response-panel [role="tab"]');
    expect(find(fixture, '.redirects').textContent).toContain(
      '302 https://dev.payments.test/old → /v1/customers',
    );
  });

  it('offers to save a binary body to a file', async () => {
    const view: ResponseView = {
      ...fixtures.responseView(),
      bodyKind: 'binary',
      body: '',
      contentType: 'image/png',
      size: 2048,
    };
    const backend = demoBackend()
      .on('SendService.SendRequest', view)
      .on('SendService.SaveResponseBody', '/home/ada/avatar.png');
    const fixture = await openRequest();
    await click(fixture, 'Send', 'app-request-editor .send');

    expect(panel(fixture).textContent).toContain('The body is binary (2 KB, image/png).');
    await click(fixture, 'Save to a file', 'app-response-panel button');
    expect(backend.argsOf('SendService.SaveResponseBody')).toEqual([[view.id]]);
    expect(panel(fixture).textContent).toContain('Saved to /home/ada/avatar.png');
  });

  it('keeps the history: refreshed after a send, a past send shown on click', async () => {
    const backend = demoBackend()
      .on('SendService.GetHistory', fixtures.history())
      .on('SendService.GetHistoryResponse', fixtures.responseView());
    const fixture = await openRequest();
    expect(backend.argsOf('SendService.GetHistory')).toContainEqual([2]);

    await click(fixture, 'History', 'app-response-panel [role="tab"]');
    const rows = buttons(fixture, 'app-response-panel .history tr');
    expect(rows).toHaveLength(1);
    expect(rows[0].textContent).toContain('201');
    rows[0].click();
    await settle(fixture);
    expect(backend.argsOf('SendService.GetHistoryResponse')).toEqual([[1]]);
    expect(panel(fixture).textContent).toContain('From the history');

    const before = backend.argsOf('SendService.GetHistory').length;
    backend.emit('history.changed', 2);
    await settle(fixture);
    expect(backend.argsOf('SendService.GetHistory').length).toBe(before + 1);
  });
});

describe('Copy as cURL', () => {
  it('copies the request as the editor holds it, variables and secrets resolved', async () => {
    const backend = demoBackend().on('CodeService.GenerateCode', {
      language: 'curl',
      code: "curl 'https://dev.payments.test/v1/customers'",
      warnings: [],
    });
    const fixture = await openRequest();

    await click(fixture, 'Copy as cURL', 'app-response-panel button');

    const [[id, , language, options]] = backend.argsOf('CodeService.GenerateCode');
    expect([id, language, options]).toEqual([2, 'curl', { replaceVars: true, showSecrets: true }]);
    expect(find(fixture, 'app-response-panel .copy').textContent?.trim()).toBe('Copied');
  });

  it('sends the request many times at once, then opens each response', async () => {
    const burst = {
      count: 3,
      concurrency: 2,
      cancelled: false,
      totalMs: 300,
      runs: [
        { index: 0, startMs: 0, durationMs: 120, status: 200, size: 10, error: '' },
        { index: 1, startMs: 2, durationMs: 180, status: 503, size: 4, error: '' },
        { index: 2, startMs: 125, durationMs: 0, status: 0, size: 0, error: 'TIMEOUT' },
      ],
      counts: [
        { status: 200, error: '', count: 1 },
        { status: 503, error: '', count: 1 },
        { status: 0, error: 'TIMEOUT', count: 1 },
      ],
      minMs: 120,
      medianMs: 120,
      p95Ms: 180,
      maxMs: 180,
      avgMs: 150,
      perSecond: 6.7,
    };
    let finish: (b: typeof burst) => void = () => undefined;
    const backend = demoBackend()
      .on('SendService.SendBurst', () => new Promise((resolve) => (finish = resolve)))
      .on('SendService.GetBurstResponse', { ...fixtures.responseView(), status: 503 });
    const fixture = await openRequest();

    await click(fixture, '', 'app-request-editor .send-more');
    const inputs = [
      ...(fixture.nativeElement as HTMLElement).querySelectorAll<HTMLInputElement>(
        '.burst-pop input',
      ),
    ];
    await type(fixture, inputs[0], '3');
    await type(fixture, inputs[1], '2');
    await click(fixture, 'Send ×3');

    const [[ws, id, , count, concurrency]] = backend.argsOf('SendService.SendBurst') as [
      [number, number, RequestDraft, number, number],
    ];
    expect([ws, id, count, concurrency]).toEqual([1, 2, 3, 2]);
    // While it runs: how far it is, and Cancel.
    backend.emit('burst.progress', { key: 2, done: 1, total: 3 });
    await settle(fixture);
    expect(panel(fixture).textContent).toContain('1 / 3 sent');
    expect(buttons(fixture, 'app-request-editor .send')[0].textContent).toContain('Cancel');

    finish(burst);
    await settle(fixture);
    expect(panel(fixture).textContent).toContain('3 sends, 2 at once, in 300 ms');
    expect(
      buttons(fixture, 'app-burst-view .counts .status').map((s) => s.textContent?.trim()),
    ).toEqual(['200 ×1', '503 ×1', 'TIMEOUT ×1']);
    expect(panel(fixture).textContent).toContain('95th percentile');

    await click(fixture, '', 'app-burst-view tbody tr[aria-label="Show the response of send 2"]');
    expect(backend.argsOf('SendService.GetBurstResponse')).toEqual([[2, 1]]);
    expect(panel(fixture).textContent).toContain('503');
    await click(fixture, 'Back to the burst (send 2)');
    expect(buttons(fixture, 'app-burst-view').length).toBe(1);

    // A single send leaves the burst.
    backend.on('SendService.SendRequest', fixtures.responseView());
    await click(fixture, 'Send', 'app-request-editor .send');
    expect(buttons(fixture, 'app-burst-view').length).toBe(0);
  });
});
