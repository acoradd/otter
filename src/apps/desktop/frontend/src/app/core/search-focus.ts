import { Injectable, signal } from '@angular/core';

/** Opens the search palette (Shift twice, Ctrl+Shift+F, the top bar's search field). */
@Injectable({ providedIn: 'root' })
export class SearchFocus {
  readonly open = signal(false);

  focus(): void {
    this.open.set(true);
  }

  close(): void {
    this.open.set(false);
  }
}
