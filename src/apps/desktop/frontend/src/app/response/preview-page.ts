/** What an HTML page holds that the preview may allow. */
export interface PageContent {
  /** Inline scripts (scripts from the network never run). */
  scripts: number;
  /** Stylesheets, images, fonts, media to fetch from the network. */
  resources: number;
  /** The page declares its own Content-Security-Policy. */
  csp: boolean;
}

/** What the preview does with the page's own policy (Settings.previewPageCsp). */
export type PageCspMode = 'origin' | 'keep' | 'ignore';

/** What an HTML preview may do beyond drawing the page. */
export interface PreviewOptions {
  scripts: boolean;
  resources: boolean;
  /** The response's URL: relative paths start there; its origin is the page's 'self'. */
  baseUrl: string;
  pageCsp: PageCspMode;
}

const CSP = 'meta[http-equiv="Content-Security-Policy" i]';
/** Script types that run: none, or JavaScript ones (not JSON-LD, templates…). */
const RUNNABLE = /^$|^(text|application)\/(x-)?(java|ecma)script$|^module$/i;

/** Reads an HTML page without running anything (DOMParser runs no script, loads nothing). */
function parse(html: string): Document {
  return new DOMParser().parseFromString(html, 'text/html');
}

/** Counts what the preview could allow on a page. */
export function analyzePage(html: string): PageContent {
  const doc = parse(html);
  const scripts = [...doc.querySelectorAll('script')].filter(
    (s) =>
      !s.hasAttribute('src') &&
      RUNNABLE.test((s.getAttribute('type') ?? '').trim()) &&
      s.textContent?.trim(),
  ).length;
  const urls = new Set<string>();
  const add = (u: string | null | undefined) => {
    const v = u?.trim();
    if (v && !/^(data:|#|javascript:|about:)/i.test(v)) {
      urls.add(v);
    }
  };
  doc
    .querySelectorAll('link[rel~="stylesheet" i][href], link[rel~="icon" i][href]')
    .forEach((l) => add(l.getAttribute('href')));
  doc
    .querySelectorAll(
      'img[src], video[src], audio[src], source[src], video[poster], input[type="image" i][src]',
    )
    .forEach((e) => {
      add(e.getAttribute('src'));
      add(e.getAttribute('poster'));
    });
  doc.querySelectorAll('[srcset]').forEach((e) =>
    e
      .getAttribute('srcset')!
      .split(',')
      .forEach((c) => add(c.trim().split(/\s+/)[0])),
  );
  const css =
    [...doc.querySelectorAll('style')].map((s) => s.textContent ?? '').join('\n') +
    [...doc.querySelectorAll('[style]')].map((e) => e.getAttribute('style')).join('\n');
  for (const m of css.matchAll(/url\(\s*['"]?([^'")]+)['"]?\s*\)|@import\s+['"]([^'"]+)['"]/gi)) {
    add(m[1] ?? m[2]);
  }
  return { scripts, resources: urls.size, csp: !!doc.querySelector(CSP) };
}

/** The origin of an http(s) URL, '' otherwise. */
function originOf(url: string): string {
  try {
    const u = new URL(url);
    return u.protocol === 'http:' || u.protocol === 'https:' ? u.origin : '';
  } catch {
    return '';
  }
}

/**
 * An HTML body made safe to draw. Otter's Content-Security-Policy comes
 * first and always applies: nothing loads from the network (only inline
 * styles and data: images); when asked, stylesheets, images, fonts and
 * media load too, relative to the response's URL; inline scripts run only
 * when asked; scripts from the network and the requests of scripts never.
 *
 * The page's own policy is written for its site: in the preview, which has
 * no origin, its 'self' matches nothing. It is read with the response's
 * origin as 'self' ("origin"), kept as written ("keep") or left out
 * ("ignore"); either way, Otter's policy still applies.
 */
export function previewDocument(html: string, o: PreviewOptions): string {
  const doc = parse(html);
  const origin = originOf(o.baseUrl);
  doc.querySelectorAll(CSP).forEach((meta) => {
    if (o.pageCsp === 'ignore') {
      meta.remove();
    } else if (o.pageCsp === 'origin' && origin) {
      meta.setAttribute(
        'content',
        (meta.getAttribute('content') ?? '').replace(/'self'/gi, origin),
      );
    }
  });

  const net = o.resources ? ' http: https:' : '';
  const policy = [
    "default-src 'none'",
    `style-src 'unsafe-inline'${net}`,
    `img-src data:${net}`,
    `font-src data:${net}`,
    `media-src${net || " 'none'"}`,
    `script-src ${o.scripts ? "'unsafe-inline'" : "'none'"}`,
    "form-action 'none'",
  ].join('; ');
  const first: Node[] = [];
  const meta = doc.createElement('meta');
  meta.setAttribute('http-equiv', 'Content-Security-Policy');
  meta.setAttribute('content', policy);
  first.push(meta);
  if (o.resources && origin) {
    const base = doc.createElement('base');
    base.setAttribute('href', o.baseUrl);
    first.push(base);
  }
  // Drawn as a browser would: light, unless the page says otherwise.
  const scheme = doc.createElement('meta');
  scheme.setAttribute('name', 'color-scheme');
  scheme.setAttribute('content', 'light');
  const style = doc.createElement('style');
  style.textContent = 'html{background:#fff;color:#000}';
  first.push(scheme, style);
  doc.head.prepend(...first);
  return '<!DOCTYPE html>' + doc.documentElement.outerHTML;
}
