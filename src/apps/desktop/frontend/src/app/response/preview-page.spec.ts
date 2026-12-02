import { analyzePage, previewDocument } from './preview-page';

const page = `<!DOCTYPE html><html><head>
<meta http-equiv="Content-Security-Policy" content="default-src 'self'; img-src 'self' assets.test">
<link rel="stylesheet" href="/app.css"><script src="/app.js"></script>
<script type="application/ld+json">{"a":1}</script>
<style>body{background:url(/bg.png)}</style>
</head><body><img src="/logo.svg" srcset="/logo.svg 1x, /logo@2x.svg 2x"><img src="data:image/png;base64,AA">
<script>document.title = 'x'</script></body></html>`;

describe('HTML preview', () => {
  it('counts what a page could load or run, without running it', () => {
    expect(analyzePage(page)).toEqual({ scripts: 1, resources: 4, csp: true });
    expect(analyzePage('<p>plain</p>')).toEqual({ scripts: 0, resources: 0, csp: false });
  });

  it("puts Otter's policy first, and reads the page's 'self' as the response's origin", () => {
    const doc = new DOMParser().parseFromString(
      previewDocument(page, {
        scripts: false,
        resources: true,
        baseUrl: 'https://www.site.test/a/b',
        pageCsp: 'origin',
      }),
      'text/html',
    );
    const metas = [...doc.querySelectorAll('meta[http-equiv="Content-Security-Policy"]')].map((m) =>
      m.getAttribute('content'),
    );
    expect(metas[0]).toContain("default-src 'none'");
    expect(metas[0]).toContain("script-src 'none'");
    expect(metas[0]).toContain('img-src data: http: https:');
    expect(metas[1]).toBe(
      'default-src https://www.site.test; img-src https://www.site.test assets.test',
    );
    expect(doc.head.firstElementChild?.getAttribute('http-equiv')).toBe('Content-Security-Policy');
    expect(doc.querySelector('base')?.getAttribute('href')).toBe('https://www.site.test/a/b');
  });

  it("keeps the page's policy as written, or leaves it out", () => {
    const keep = previewDocument(page, {
      scripts: true,
      resources: false,
      baseUrl: 'https://www.site.test/',
      pageCsp: 'keep',
    });
    expect(keep).toContain("default-src 'self'");
    expect(keep).toContain("script-src 'unsafe-inline'");
    expect(keep).not.toContain('<base'); // nothing to load: no base
    const ignore = previewDocument(page, {
      scripts: false,
      resources: false,
      baseUrl: 'https://www.site.test/',
      pageCsp: 'ignore',
    });
    expect(ignore).not.toContain("'self'");
    expect(ignore).toContain("default-src 'none'"); // Otter's stays
  });
});
