import { Injectable, signal } from '@angular/core';

/** Asks the search box for the focus (Ctrl+K, Ctrl+P). */
@Injectable({ providedIn: 'root' })
export class SearchFocus {
  readonly requests = signal(0);

  focus(): void {
    this.requests.update((n) => n + 1);
  }
}
