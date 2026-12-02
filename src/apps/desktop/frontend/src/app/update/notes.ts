/** A run of text, bold or not. */
export interface NoteText {
  text: string;
  bold: boolean;
}

/** A line of release notes: a heading, a list item, or a paragraph. */
export interface NoteBlock {
  kind: 'heading' | 'item' | 'text';
  parts: NoteText[];
}

/**
 * Reads the Markdown git-cliff writes for release notes (cliff.toml):
 * headings, "- " items, **bold**. Anything else is plain text; nothing is
 * read as HTML.
 */
export function readNotes(markdown: string): NoteBlock[] {
  const blocks: NoteBlock[] = [];
  for (const raw of markdown.split(/\r?\n/)) {
    const line = raw.trim();
    if (!line) {
      continue;
    }
    const heading = /^#{1,6}\s+(.*)$/.exec(line);
    const item = /^[-*]\s+(.*)$/.exec(line);
    if (heading) {
      blocks.push({ kind: 'heading', parts: inline(heading[1]) });
    } else if (item) {
      blocks.push({ kind: 'item', parts: inline(item[1]) });
    } else {
      blocks.push({ kind: 'text', parts: inline(line) });
    }
  }
  return blocks;
}

function inline(text: string): NoteText[] {
  return text
    .split(/(\*\*[^*]+\*\*)/)
    .filter((p) => p !== '')
    .map((p) =>
      p.startsWith('**') && p.endsWith('**') && p.length > 4
        ? { text: p.slice(2, -2), bold: true }
        : { text: p, bold: false },
    );
}
