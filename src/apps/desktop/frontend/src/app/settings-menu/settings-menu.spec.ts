import { TestBed } from '@angular/core/testing';

import { click, find, render, settle, text } from '../../testing/render';
import { demoBackend, fixtures, updateState } from '../../testing/workspace';
import { AppSettings } from '../core/settings.store';
import { SettingsMenu } from './settings-menu';

describe('SettingsMenu', () => {
  afterEach(() => delete document.documentElement.dataset['theme']);

  it('changes the language and the theme through Go', async () => {
    const backend = demoBackend();
    const fixture = await render(SettingsMenu);
    await TestBed.inject(AppSettings).load();

    find(fixture, 'button[aria-label="Settings"]').click();
    await settle(fixture);
    expect(find(fixture, '.seg button.active').textContent?.trim()).toBe('System');

    await click(fixture, 'Français');
    await click(fixture, 'Dark');
    expect(backend.argsOf('SettingsService.SetLanguage')).toEqual([['fr']]);
    expect(backend.argsOf('SettingsService.SetTheme')).toEqual([['dark']]);
  });

  it('applies the theme Go broadcasts', async () => {
    const backend = demoBackend();
    const fixture = await render(SettingsMenu);
    await TestBed.inject(AppSettings).load();

    backend.emit('settings.changed', { ...fixtures.settings(), theme: 'light' });
    await settle(fixture);
    expect(document.documentElement.dataset['theme']).toBe('light');

    backend.emit('settings.changed', { ...fixtures.settings(), theme: 'system' });
    await settle(fixture);
    expect(document.documentElement.dataset['theme']).toBeUndefined();
  });

  it('shows the version, checks for updates, and turns automatic checks off', async () => {
    const backend = demoBackend().on('UpdateService.CheckForUpdates', {
      ...updateState(),
      status: 'upToDate',
      checkedAt: 1,
    });
    const fixture = await render(SettingsMenu);
    await TestBed.inject(AppSettings).load();
    await settle(fixture);
    find(fixture, 'button[aria-label="Settings"]').click();
    await settle(fixture);

    await click(fixture, 'Updates', '[role="tab"]');
    expect(text(fixture)).toContain('Version 1.0.0 · not checked yet');
    await click(fixture, 'Check now');
    expect(backend.argsOf('UpdateService.CheckForUpdates')).toEqual([[]]);
    expect(text(fixture)).toContain('Version 1.0.0 · up to date');

    const auto = [...(fixture.nativeElement as HTMLElement).querySelectorAll('label.check')]
      .find((l) => l.textContent?.includes('Check for updates automatically'))!
      .querySelector('input') as HTMLInputElement;
    expect(auto.checked).toBe(true);
    auto.click();
    await settle(fixture);
    expect(backend.argsOf('UpdateService.SetAutoCheck')).toEqual([[false]]);
  });

  it('says a development version does not update', async () => {
    demoBackend().on('UpdateService.GetUpdateState', {
      ...updateState(),
      current: 'dev',
      dev: true,
    });
    const fixture = await render(SettingsMenu);
    await TestBed.inject(AppSettings).load();
    await settle(fixture);
    find(fixture, 'button[aria-label="Settings"]').click();
    await settle(fixture);
    await click(fixture, 'Updates', '[role="tab"]');
    expect(text(fixture)).toContain('Development version: no updates.');
    expect(text(fixture)).not.toContain('Check now');
  });

  it("opens a settings window, and sets what the HTML preview does with a page's policy", async () => {
    const backend = demoBackend();
    const fixture = await render(SettingsMenu);
    await TestBed.inject(AppSettings).load();
    find(fixture, 'button[aria-label="Settings"]').click();
    await settle(fixture);
    expect(find(fixture, '[role="dialog"] h2').textContent?.trim()).toBe('Settings');
    expect(
      [...(fixture.nativeElement as HTMLElement).querySelectorAll('[role="tab"]')].map((b) =>
        b.textContent?.trim(),
      ),
    ).toEqual(['General', 'HTML preview', 'Updates']);

    await click(fixture, 'HTML preview', '[role="tab"]');
    expect(find(fixture, '.choice.active').textContent).toContain(
      "Adapt it: 'self' is the response's origin",
    );
    await click(fixture, 'Ignore it', 'label.choice');
    expect(backend.argsOf('SettingsService.SetPreviewPageCSP')).toEqual([['ignore']]);

    await click(fixture, '', '[role="dialog"] .head .icon-btn');
    expect((fixture.nativeElement as HTMLElement).querySelector('[role="dialog"]')).toBeNull();
  });
});
