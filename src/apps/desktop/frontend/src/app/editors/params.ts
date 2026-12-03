import { ParamRow } from '@bindings/apps/desktop';

/** A row of the Params tab: a query parameter as written in the URL (not decoded). */
export interface QueryParam {
  key: string;
  value: string;
  enabled: boolean;
  /** Written "key=" rather than "key": kept when the URL is rewritten. */
  equals?: boolean;
}

interface Parts {
  /** The URL up to "?" (all of it without a query). */
  base: string;
  /** What follows "?", null without one. */
  query: string | null;
  /** "#…", or "". */
  hash: string;
}

function split(url: string): Parts {
  const q = url.indexOf('?');
  if (q < 0) {
    return { base: url, query: null, hash: '' };
  }
  const rest = url.slice(q + 1);
  const h = rest.indexOf('#');
  return {
    base: url.slice(0, q),
    query: h < 0 ? rest : rest.slice(0, h),
    hash: h < 0 ? '' : rest.slice(h),
  };
}

/**
 * The query parameters of a request in order: those of its URL, with the
 * disabled ones at their place. Go splits the URL the same way
 * (importexport.QueryParams).
 */
export function paramsOf(url: string, disabled: readonly ParamRow[] | null): QueryParam[] {
  const { query } = split(url);
  const on: QueryParam[] =
    query === null
      ? []
      : query.split('&').map((pair) => {
          const eq = pair.indexOf('=');
          return eq < 0
            ? { key: pair, value: '', enabled: true }
            : { key: pair.slice(0, eq), value: pair.slice(eq + 1), enabled: true, equals: true };
        });
  const out: QueryParam[] = [];
  let next = 0;
  for (const d of disabled ?? []) {
    while (next < on.length && out.length < d.at) {
      out.push(on[next++]);
    }
    out.push({ key: d.key, value: d.value, enabled: false });
  }
  return out.concat(on.slice(next));
}

/** What would end a key or a value in the URL is escaped; the rest is kept as typed. */
const escapeKey = (s: string) =>
  s.replace(/[&=#]/g, (c) => '%' + c.charCodeAt(0).toString(16).toUpperCase());
const escapeValue = (s: string) =>
  s.replace(/[&#]/g, (c) => '%' + c.charCodeAt(0).toString(16).toUpperCase());

/**
 * Writes the rows back: the enabled ones in the URL's query (its path and
 * fragment unchanged), the disabled ones aside at their place.
 */
export function withParams(
  url: string,
  rows: readonly QueryParam[],
): { url: string; disabledParams: ParamRow[] } {
  const { base, hash } = split(url);
  const pairs: string[] = [];
  const disabledParams: ParamRow[] = [];
  rows.forEach((r, at) => {
    if (!r.enabled) {
      disabledParams.push({ key: r.key, value: r.value, at });
      return;
    }
    const key = escapeKey(r.key);
    pairs.push(r.value || r.equals ? `${key}=${escapeValue(r.value)}` : key);
  });
  return { url: base + (pairs.length ? '?' + pairs.join('&') : '') + hash, disabledParams };
}
