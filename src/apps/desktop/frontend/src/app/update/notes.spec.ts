import { readNotes } from './notes';

describe('release notes', () => {
  it('reads headings, items and bold text, nothing as HTML', () => {
    expect(
      readNotes(
        '## Otter desktop 1.1.0\n\n### Features\n- **search**: Faster (abc1234)\n<img src=x>',
      ),
    ).toEqual([
      { kind: 'heading', parts: [{ text: 'Otter desktop 1.1.0', bold: false }] },
      { kind: 'heading', parts: [{ text: 'Features', bold: false }] },
      {
        kind: 'item',
        parts: [
          { text: 'search', bold: true },
          { text: ': Faster (abc1234)', bold: false },
        ],
      },
      { kind: 'text', parts: [{ text: '<img src=x>', bold: false }] },
    ]);
  });
});
