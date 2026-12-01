import { TestBed } from '@angular/core/testing';
import { CodeOptions, CodeView, RequestDraft } from '@bindings/apps/desktop';

import { backendFailure } from '../../testing/backend';
import { choose, click, find, render, settle, text } from '../../testing/render';
import { demoBackend, fixtures } from '../../testing/workspace';
import { AppSettings } from '../core/settings.store';
import { TabsStore } from '../core/tabs.store';
import { WorkspaceStore } from '../core/workspace.store';
import { Shell } from '../shell/shell';

const languages = [
  { id: 'curl', name: 'cURL (bash)', extension: '.sh', monaco: 'shell' },
  { id: 'python', name: 'Python requests', extension: '.py', monaco: 'python' },
];
const view = (code: string, warnings: CodeView['warnings'] = []): CodeView => ({
  language: 'curl',
  code,
  warnings,
});

async function openPanel() {
  const fixture = await render(Shell);
  await TestBed.inject(AppSettings).load();
  await TestBed.inject(WorkspaceStore).refresh();
  await TestBed.inject(TabsStore).open('request', 2);
  await settle(fixture);
  find(fixture, 'app-request-editor .code-btn').click();
  await settle(fixture);
  await new Promise((r) => setTimeout(r, 20));
  await settle(fixture);
  return fixture;
}

describe('Generate code', () => {
  it('shows the code of the draft, with values but secrets hidden by default', async () => {
    const backend = demoBackend()
      .on('CodeService.GetLanguages', languages)
      .on(
        'CodeService.GenerateCode',
        view("curl 'https://dev.payments.test/v1/customers'", [
          { code: 'UNRESOLVED_VAR', params: { name: 'requestId' } },
        ]),
      );
    const fixture = await openPanel();

    const [[id, draft, lang, options]] = backend.argsOf('CodeService.GenerateCode') as [
      [number, RequestDraft, string, CodeOptions],
    ];
    expect([id, lang, options]).toEqual([2, 'curl', { replaceVars: true, showSecrets: false }]);
    expect(draft.url).toBe(fixtures.requestView().draft.url);
    expect((find(fixture, 'app-code-panel textarea') as HTMLTextAreaElement).value).toContain(
      "curl 'https://dev.payments.test",
    );
    expect(text(fixture)).toContain('{{requestId}} is not defined.');
  });

  it('remembers the language and follows the switches', async () => {
    const backend = demoBackend()
      .on('CodeService.GetLanguages', languages)
      .on('CodeService.GenerateCode', view('code'));
    const fixture = await openPanel();

    await choose(fixture, find(fixture, 'app-code-panel select') as HTMLSelectElement, 'python');
    expect(backend.argsOf('SettingsService.SetCodeLanguage')).toEqual([['python']]);

    const [replace, secrets] = [
      ...(fixture.nativeElement as HTMLElement).querySelectorAll<HTMLInputElement>(
        'app-code-panel input[type="checkbox"]',
      ),
    ];
    secrets.click();
    await settle(fixture);
    await new Promise((r) => setTimeout(r, 200));
    expect(
      (
        backend.argsOf('CodeService.GenerateCode').at(-1) as [
          number,
          RequestDraft,
          string,
          CodeOptions,
        ]
      )[3],
    ).toEqual({
      replaceVars: true,
      showSecrets: true,
    });
    replace.click();
    await settle(fixture);
    expect(secrets.disabled).toBe(true); // without values, no secrets to show
  });

  it('copies and saves', async () => {
    const backend = demoBackend()
      .on('CodeService.GetLanguages', languages)
      .on('CodeService.GenerateCode', view('echo hi'))
      .on('CodeService.SaveCode', '/home/ada/request.sh');
    const fixture = await openPanel();

    await click(fixture, 'Copy', 'app-code-panel button');
    expect(text(fixture)).toContain('Copied to the clipboard.');
    await click(fixture, 'Save to a file', 'app-code-panel button');
    expect(backend.argsOf('CodeService.SaveCode')).toEqual([['curl', 'echo hi']]);
    expect(text(fixture)).toContain('Saved to /home/ada/request.sh');
  });

  it('shows a refusal and closes', async () => {
    demoBackend()
      .on('CodeService.GetLanguages', languages)
      .on('CodeService.GenerateCode', () => {
        throw backendFailure('UNKNOWN_LANGUAGE', { language: 'cobol' });
      });
    const fixture = await openPanel();
    expect(find(fixture, 'app-code-panel [role="alert"]').textContent).toContain(
      'Otter cannot write code in cobol.',
    );
    await click(fixture, '', 'app-code-panel .head .icon-btn');
    expect((fixture.nativeElement as HTMLElement).querySelector('app-code-panel')).toBeNull();
  });
});
