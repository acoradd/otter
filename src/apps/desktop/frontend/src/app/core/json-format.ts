import { prettyMarkup } from './markup';

/**
 * Indents a JSON body as written: two spaces, one member per line. It reads
 * tokens, not values, so numbers keep their digits (no rounding past 2^53)
 * and {{variables}} may stand anywhere a value can, quoted or not. null when
 * the text is not JSON (an unclosed string or bracket, a stray closer).
 */
export function formatJson(text: string): string | null {
  let out = '';
  let depth = 0;
  const stack: string[] = [];
  const pad = () => '\n' + '  '.repeat(depth);
  let i = 0;
  const n = text.length;
  while (i < n) {
    const c = text[i];
    if (/\s/.test(c)) {
      i++;
      continue;
    }
    if (c === '"') {
      let j = i + 1;
      while (j < n && text[j] !== '"') {
        j += text[j] === '\\' ? 2 : 1;
      }
      if (j >= n) {
        return null; // unclosed string
      }
      out += text.slice(i, j + 1);
      i = j + 1;
      continue;
    }
    if (c === '{' && text[i + 1] === '{') {
      const end = text.indexOf('}}', i + 2);
      if (end < 0) {
        return null;
      }
      out += text.slice(i, end + 2);
      i = end + 2;
      continue;
    }
    if (c === '{' || c === '[') {
      const close = c === '{' ? '}' : ']';
      // An empty object or array stays on one line.
      let j = i + 1;
      while (j < n && /\s/.test(text[j])) {
        j++;
      }
      if (text[j] === close) {
        out += c + close;
        i = j + 1;
        continue;
      }
      stack.push(close);
      depth++;
      out += c + pad();
      i++;
      continue;
    }
    if (c === '}' || c === ']') {
      if (stack.pop() !== c) {
        return null;
      }
      depth--;
      out += pad() + c;
      i++;
      continue;
    }
    if (c === ',') {
      out += ',' + (stack.length ? pad() : ' ');
      i++;
      continue;
    }
    if (c === ':') {
      out += ': ';
      i++;
      continue;
    }
    // A literal: number, true, false, null, or anything else up to a delimiter.
    let j = i;
    while (j < n && !/[\s,:{}[\]"]/.test(text[j])) {
      j++;
    }
    if (j === i) {
      return null;
    }
    out += text.slice(i, j);
    i = j;
  }
  return stack.length ? null : out;
}

/** The body indented for its type (JSON or XML), null when it cannot be. */
export function formatBody(bodyType: string, text: string): string | null {
  if (!text.trim()) {
    return null;
  }
  switch (bodyType) {
    case 'json':
      return formatJson(text);
    case 'xml':
      return prettyMarkup(text, false);
  }
  return null;
}

/** The body types Otter can format. */
export const FORMATTABLE = new Set(['json', 'xml']);
