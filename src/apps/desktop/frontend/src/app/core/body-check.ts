import { ResolvedVar } from '@bindings/internal/resolve';

/**
 * Checks a JSON or XML body as it will be sent. A {{variable}} may stand
 * wherever Go replaces it; its value (or, drawn when sending, a value of the
 * same shape) is checked where it lands: a string left unquoted in JSON, a
 * quote that ends a string, a < in XML text are warnings. A broken syntax is
 * an error. Monaco's own JSON check knows nothing of variables and is off.
 */
export interface BodyIssue {
  /** Offset of the issue in the text, and how many characters it covers. */
  offset: number;
  length: number;
  severity: 'error' | 'warning';
  /** i18n key under editor.check. */
  code: string;
  params?: Record<string, string>;
}

type Vars = ReadonlyMap<string, ResolvedVar> | null | undefined;

/** {{name}} at a position, as Go reads it. */
const PLACEHOLDER = /\{\{\s*(\$?[\w.-]+)\s*\}\}/y;
const PLACEHOLDERS = /\{\{\s*(\$?[\w.-]+)\s*\}\}/g;
const NUMBER = /-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?/y;
const LITERAL = /true|false|null/y;
const DELIMITER = /[\s,:{}[\]"]/;

/**
 * The value a variable is sent with, null when it cannot be known here
 * (defined nowhere: already shown in red; or still holding a variable).
 */
function valueOf(vars: Vars, name: string): string | null {
  const v = vars?.get(name);
  if (!v?.source) {
    return null;
  }
  const value = v.computed ? (v.example ?? null) : v.value;
  return value === null || value.includes('{{') ? null : value;
}

class Stop extends Error {}

/** The issues of a JSON body: the first syntax error, and the variables that break it. */
export function checkJson(text: string, vars?: Vars): BodyIssue[] {
  const issues: BodyIssue[] = [];
  if (!text.trim()) {
    return issues;
  }
  let i = 0;
  const n = text.length;
  const fail = (code: string, offset = i, length = 1): never => {
    issues.push({
      offset: Math.min(offset, n),
      length: offset >= n ? 0 : length,
      severity: 'error',
      code,
    });
    throw new Stop();
  };
  const warn = (code: string, offset: number, length: number, name: string) =>
    issues.push({ offset, length, severity: 'warning', code, params: { name } });
  const space = () => {
    while (i < n && /\s/.test(text[i])) {
      i++;
    }
  };
  const sticky = (re: RegExp): RegExpExecArray | null => {
    re.lastIndex = i;
    return re.exec(text);
  };
  // A word up to a delimiter: what an unexpected token covers.
  const word = () => {
    let j = i;
    while (j < n && !DELIMITER.test(text[j])) {
      j++;
    }
    return Math.max(1, j - i);
  };

  const string = () => {
    const start = i++;
    while (i < n && text[i] !== '"') {
      if (text[i] === '\n') {
        fail('unclosedString', start, i - start);
      }
      if (text[i] === '\\') {
        const e = text[i + 1];
        if (
          e === 'u'
            ? !/^[0-9a-fA-F]{4}$/.test(text.slice(i + 2, i + 6))
            : !e || !'"\\/bfnrt'.includes(e)
        ) {
          fail('badEscape', i, 2);
        }
        i += e === 'u' ? 6 : 2;
        continue;
      }
      i++;
    }
    if (i >= n) {
      fail('unclosedString', start, n - start);
    }
    // Variables inside the string: their value must not end or break it.
    for (const m of text.slice(start + 1, i).matchAll(PLACEHOLDERS)) {
      const value = valueOf(vars, m[1]);
      if (value !== null) {
        try {
          JSON.parse('"' + value + '"');
        } catch {
          warn('varBreaksString', start + 1 + m.index, m[0].length, m[1]);
        }
      }
    }
    i++;
  };

  // An unquoted {{name}}: its value must be JSON there (a string, for a key).
  const placeholder = (key: boolean): boolean => {
    const m = sticky(PLACEHOLDER);
    if (!m) {
      return false;
    }
    const value = valueOf(vars, m[1]);
    if (value !== null) {
      const ok =
        checkJson(value).length === 0 && value.trim() !== '' && (!key || value.trim()[0] === '"');
      if (!ok) {
        warn(key ? 'varNotKey' : 'varNotJson', i, m[0].length, m[1]);
      }
    }
    i += m[0].length;
    return true;
  };

  const value = (): void => {
    space();
    if (i >= n) {
      fail('expectedValue');
    }
    const c = text[i];
    if (c === '{' && text[i + 1] === '{' && placeholder(false)) {
      return;
    }
    if (c === '{' || c === '[') {
      container(c === '{' ? '}' : ']');
      return;
    }
    if (c === '"') {
      string();
      return;
    }
    if (c === '-' || (c >= '0' && c <= '9')) {
      const len = sticky(NUMBER)?.[0].length ?? 0;
      if (!len || (i + len < n && !DELIMITER.test(text[i + len]))) {
        fail('badNumber', i, word());
      }
      i += len;
      return;
    }
    const lit = sticky(LITERAL)?.[0].length ?? 0;
    if (lit && (i + lit >= n || DELIMITER.test(text[i + lit]))) {
      i += lit;
      return;
    }
    fail('}],:'.includes(c) ? 'expectedValue' : 'unexpected', i, word());
  };

  // Past the end, the opening bracket is what is wrong: it is not closed.
  const expect = (code: string, open: number): never =>
    i >= n ? fail('unclosed', open, 1) : fail(code, i, word());

  const container = (close: '}' | ']'): void => {
    const open = i++;
    space();
    if (text[i] === close) {
      i++;
      return;
    }
    for (;;) {
      if (close === '}') {
        space();
        if (text[i] === '"') {
          string();
        } else if (!(text[i] === '{' && text[i + 1] === '{' && placeholder(true))) {
          expect('expectedKey', open);
        }
        space();
        if (text[i] !== ':') {
          expect('expectedColon', open);
        }
        i++;
      }
      value();
      space();
      if (text[i] === ',') {
        i++;
        continue;
      }
      if (text[i] === close) {
        i++;
        return;
      }
      expect('expectedCommaOrClose', open);
    }
  };

  try {
    value();
    space();
    if (i < n) {
      fail('trailing', i, n - i);
    }
  } catch (e) {
    if (!(e instanceof Stop)) {
      throw e;
    }
  }
  return issues;
}

const NAME = /[A-Za-z_:][\w.:-]*/y;
const ENTITY = /&(?:[A-Za-z_][\w.-]*|#\d+|#x[0-9a-fA-F]+);/y;

/** The issues of an XML body: the first syntax error, and the variables that break it. */
export function checkXml(text: string, vars?: Vars): BodyIssue[] {
  const issues: BodyIssue[] = [];
  if (!text.trim()) {
    return issues;
  }
  let i = 0;
  const n = text.length;
  const fail = (code: string, offset = i, length = 1, params?: Record<string, string>): never => {
    issues.push({
      offset: Math.min(offset, n),
      length: offset >= n ? 0 : length,
      severity: 'error',
      code,
      params,
    });
    throw new Stop();
  };
  const sticky = (re: RegExp): RegExpExecArray | null => {
    re.lastIndex = i;
    return re.exec(text);
  };
  const skipTo = (end: string, open: number) => {
    const j = text.indexOf(end, i);
    if (j < 0) {
      fail('unclosed', open, end.length);
    }
    i = j + end.length;
  };
  /** Checks & and the variables of a text or attribute value, from i to end. */
  const content = (end: number, quote: string) => {
    while (i < end) {
      const c = text[i];
      if (c === '{' && text[i + 1] === '{') {
        const m = sticky(PLACEHOLDER);
        if (m && i + m[0].length <= end) {
          const value = valueOf(vars, m[1]);
          if (
            value !== null &&
            (/</.test(value) || (quote && value.includes(quote)) || bareAmp(value))
          ) {
            issues.push({
              offset: i,
              length: m[0].length,
              severity: 'warning',
              code: 'varBreaksXml',
              params: { name: m[1] },
            });
          }
          i += m[0].length;
          continue;
        }
      }
      if (c === '&') {
        const m = sticky(ENTITY);
        if (!m) {
          fail('badEntity', i, 1);
        }
        i += m![0].length;
        continue;
      }
      i++;
    }
  };

  const stack: { name: string; at: number }[] = [];
  let roots = 0;
  try {
    while (i < n) {
      if (text[i] !== '<') {
        const end = text.indexOf('<', i) < 0 ? n : text.indexOf('<', i);
        if (!stack.length) {
          // Outside the root: only spaces and variables.
          const rest = text.slice(i, end).replace(PLACEHOLDERS, '');
          if (rest.trim()) {
            fail('textOutsideRoot', i + rest.search(/\S/), 1);
          }
        }
        content(end, '');
        i = end;
        continue;
      }
      const open = i;
      if (text.startsWith('<?', i)) {
        i += 2;
        skipTo('?>', open);
      } else if (text.startsWith('<!--', i)) {
        i += 4;
        skipTo('-->', open);
      } else if (text.startsWith('<![CDATA[', i)) {
        i += 9;
        skipTo(']]>', open);
      } else if (text.startsWith('<!', i)) {
        i += 2;
        skipTo('>', open);
      } else if (text[i + 1] === '/') {
        i += 2;
        const name = sticky(NAME)?.[0];
        if (!name) {
          fail('unexpected', i, 1);
        }
        i += name!.length;
        while (i < n && /\s/.test(text[i])) {
          i++;
        }
        if (text[i] !== '>') {
          fail(i >= n ? 'unclosed' : 'unexpected', i >= n ? open : i, 1);
        }
        const top = stack.pop();
        if (!top || top.name !== name) {
          fail('mismatchedTag', open, i + 1 - open, { name: name!, expected: top?.name ?? '' });
        }
        i++;
      } else {
        i++;
        const name = sticky(NAME)?.[0];
        if (!name) {
          fail('unexpected', i, 1);
        }
        if (!stack.length && ++roots > 1) {
          fail('multipleRoots', open, name!.length + 1);
        }
        i += name!.length;
        for (;;) {
          const before = i;
          while (i < n && /\s/.test(text[i])) {
            i++;
          }
          if (i >= n) {
            fail('unclosed', open, name!.length + 1);
          }
          if (text.startsWith('/>', i)) {
            i += 2;
            break;
          }
          if (text[i] === '>') {
            i++;
            stack.push({ name: name!, at: open });
            break;
          }
          const attr = i > before ? sticky(NAME)?.[0] : undefined;
          if (!attr) {
            fail('badAttribute', i, 1);
          }
          i += attr!.length;
          if (text[i] !== '=' || (text[i + 1] !== '"' && text[i + 1] !== "'")) {
            fail('badAttribute', i - attr!.length, attr!.length);
          }
          const quote = text[i + 1];
          i += 2;
          const end = text.indexOf(quote, i);
          if (end < 0 || text.slice(i, end).includes('<')) {
            fail('badAttribute', i - attr!.length - 2, attr!.length);
          }
          content(end, quote);
          i = end + 1;
        }
      }
    }
    if (stack.length) {
      const top = stack[stack.length - 1];
      fail('unclosedTag', top.at, top.name.length + 1, { name: top.name });
    }
  } catch (e) {
    if (!(e instanceof Stop)) {
      throw e;
    }
  }
  return issues;
}

/** A & that does not start an entity. */
function bareAmp(value: string): boolean {
  for (let i = value.indexOf('&'); i >= 0; i = value.indexOf('&', i + 1)) {
    ENTITY.lastIndex = i;
    if (!ENTITY.exec(value)) {
      return true;
    }
  }
  return false;
}

/** The issues of a body of a type Otter checks (JSON, XML); none for the others. */
export function checkBody(bodyType: string, text: string, vars?: Vars): BodyIssue[] {
  switch (bodyType) {
    case 'json':
      return checkJson(text, vars);
    case 'xml':
      return checkXml(text, vars);
  }
  return [];
}
