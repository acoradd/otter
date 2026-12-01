import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { TranslocoDirective } from '@jsverse/transloco';

import { WorkspaceStore } from '../core/workspace.store';
import { Tree } from '../tree/tree';
import { SearchBox } from '../search/search-box';

/** The sidebar: search, then the tree of the open workspace (its pickers live in the top bar). */
@Component({
  selector: 'app-sidebar',
  imports: [TranslocoDirective, Tree, SearchBox],
  templateUrl: './sidebar.html',
  styleUrl: './sidebar.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class Sidebar {
  protected readonly store = inject(WorkspaceStore);
}
