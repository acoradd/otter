import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import { TranslocoDirective, TranslocoService } from '@jsverse/transloco';
import { Clipboard } from '@wailsio/runtime';
import { CodeService, CodeView, RequestDraft } from '@bindings/apps/desktop';
import { Language } from '@bindings/internal/codegen';

import { CodeEditor, CodeLanguage } from '../code-editor/code-editor';
import { BackendError, backendError } from '../core/backend-error';
import { errorKey } from '../core/error-key';
import { PREVIEW_DEBOUNCE } from '../core/preview.store';
import { dragResize } from '../core/resize';
import { WorkspaceStore } from '../core/workspace.store';
import { AppSettings } from '../core/settings.store';

/**
 * Generate code: the final request in a language, from the same preview Otter
 * sends. Variables can stay as {{name}}; secrets stay hidden unless asked.
 */
@Component({
  selector: 'app-code-panel',
  imports: [TranslocoDirective, CodeEditor],
  templateUrl: './code-panel.html',
  styleUrl: './code-panel.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: {
    role: 'dialog',
    '(keydown.escape)': 'closed.emit()',
    '[style.width.px]': 'width()',
  },
})
export class CodePanel {
  readonly requestId = input.required<number>();
  readonly draft = input.required<RequestDraft>();
  readonly closed = output<void>();

  private readonly settings = inject(AppSettings);
  private readonly workspaces = inject(WorkspaceStore);
  /** The width while dragging the left edge; else the remembered one. */
  private readonly dragged = signal<number | null>(null);
  protected readonly width = computed(
    () => this.dragged() ?? this.settings.value()?.codePanelWidth ?? 560,
  );

  /** Drags the left edge; the width is remembered. */
  protected resize(event: PointerEvent): void {
    const right = (event.currentTarget as HTMLElement).parentElement!.getBoundingClientRect().right;
    dragResize(
      event,
      (e) => this.dragged.set(Math.min(1200, Math.max(320, right - e.clientX))),
      () => {
        const w = this.dragged();
        if (w !== null) {
          void this.settings.setPanelSize('codePanel', w).then(() => this.dragged.set(null));
        }
      },
    );
  }
  private readonly transloco = inject(TranslocoService);

  protected readonly languages = signal<Language[]>([]);
  protected readonly language = computed(() => this.settings.value()?.codeLanguage || 'curl');
  protected readonly replaceVars = signal(true);
  protected readonly showSecrets = signal(false);
  protected readonly view = signal<CodeView | null>(null);
  protected readonly error = signal<BackendError | null>(null);
  protected readonly notice = signal('');
  protected readonly monaco = computed(
    () =>
      (this.languages().find((l) => l.id === this.language())?.monaco ??
        'plaintext') as CodeLanguage,
  );

  private timer: ReturnType<typeof setTimeout> | undefined;
  private sequence = 0;

  constructor() {
    void CodeService.GetLanguages().then((list) => this.languages.set(list ?? []));
    // Regenerated shortly after any change: the draft, the language, the switches.
    effect(() => {
      const args = [
        this.requestId(),
        this.draft(),
        this.language(),
        this.replaceVars(),
        this.showSecrets(),
      ] as const;
      untracked(() => {
        clearTimeout(this.timer);
        this.timer = setTimeout(
          () => void this.generate(...args),
          this.view() ? PREVIEW_DEBOUNCE : 0,
        );
      });
    });
    inject(DestroyRef).onDestroy(() => clearTimeout(this.timer));
  }

  private async generate(
    id: number,
    draft: RequestDraft,
    language: string,
    replaceVars: boolean,
    showSecrets: boolean,
  ): Promise<void> {
    const seq = ++this.sequence;
    try {
      const options = { replaceVars, showSecrets };
      const view =
        id < 0 // a request not saved yet
          ? await CodeService.GenerateDraftCode(
              this.workspaces.currentId(),
              draft,
              language,
              options,
            )
          : await CodeService.GenerateCode(id, draft, language, options);
      if (seq === this.sequence) {
        this.view.set(view);
        this.error.set(null);
      }
    } catch (err) {
      if (seq === this.sequence) {
        this.error.set(backendError(err));
      }
    }
  }

  protected setLanguage(id: string): void {
    void this.settings.setLanguageOfCode(id);
  }

  protected async copy(): Promise<void> {
    const code = this.view()?.code ?? '';
    await Clipboard.SetText(code);
    this.notice.set(this.transloco.translate('codegen.copied'));
  }

  protected async save(): Promise<void> {
    try {
      const path = await CodeService.SaveCode(this.language(), this.view()?.code ?? '');
      if (path) {
        this.notice.set(this.transloco.translate('codegen.savedTo', { path }));
      }
    } catch (err) {
      this.error.set(backendError(err));
    }
  }

  protected errorKey(code: string): string {
    return errorKey(this.transloco, code);
  }
}
