import { ChangeDetectionStrategy, Component, inject, output } from '@angular/core';
import { TranslocoDirective } from '@jsverse/transloco';

import { WorkspaceStore } from '../core/workspace.store';
import { Tree } from '../tree/tree';

/**
 * The sidebar: the tree of the open workspace, then how many requests it
 * holds and how many runtime variables are set (its pickers and the search
 * live in the top bar).
 */
@Component({
  selector: 'app-sidebar',
  imports: [TranslocoDirective, Tree],
  templateUrl: './sidebar.html',
  styleUrl: './sidebar.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class Sidebar {
  protected readonly store = inject(WorkspaceStore);
  /** The runtime variables count was clicked: show them. */
  readonly runtimeVars = output<void>();
}
