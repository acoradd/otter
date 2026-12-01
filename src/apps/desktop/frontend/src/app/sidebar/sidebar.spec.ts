import { TestBed } from '@angular/core/testing';

import { render, settle, text } from '../../testing/render';
import { demoBackend, emptyBackend } from '../../testing/workspace';
import { AppSettings } from '../core/settings.store';
import { WorkspaceStore } from '../core/workspace.store';
import { Sidebar } from './sidebar';

async function renderSidebar() {
  const fixture = await render(Sidebar);
  await TestBed.inject(AppSettings).load();
  await TestBed.inject(WorkspaceStore).refresh();
  await settle(fixture);
  return fixture;
}

describe('Sidebar', () => {
  it('shows the search and the tree of the open workspace', async () => {
    demoBackend();
    const fixture = await renderSidebar();

    expect(fixture.nativeElement.querySelector('app-search-box')).not.toBeNull();
    expect(fixture.nativeElement.querySelector('app-tree')).not.toBeNull();
  });

  it('says when there is no workspace yet', async () => {
    emptyBackend();
    const fixture = await renderSidebar();

    expect(text(fixture)).toContain('No workspace yet');
  });
});
