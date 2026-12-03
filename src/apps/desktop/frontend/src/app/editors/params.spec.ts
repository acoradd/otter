import { paramsOf, withParams } from './params';

describe('query parameters', () => {
  it('reads the URL as written, the disabled ones at their place', () => {
    expect(paramsOf('https://a.test/x', [])).toEqual([]);
    expect(paramsOf('{{base}}/x?q=a%20b&flag&e=#top', null)).toEqual([
      { key: 'q', value: 'a%20b', enabled: true, equals: true },
      { key: 'flag', value: '', enabled: true },
      { key: 'e', value: '', enabled: true, equals: true },
    ]);
    expect(
      paramsOf('/x?a=1&c=3', [
        { key: 'b', value: '2', at: 1 },
        { key: 'd', value: '', at: 9 },
      ]).map((p) => `${p.enabled ? '' : '!'}${p.key}`),
    ).toEqual(['a', '!b', 'c', '!d']);
    // "x?": the row just added.
    expect(paramsOf('/x?', [])).toEqual([{ key: '', value: '', enabled: true }]);
  });

  it('writes the rows back, keeping the path and the fragment', () => {
    const rows = paramsOf('{{base}}/x?a=1&flag&e=#top', [{ key: 'b', value: '2', at: 1 }]);
    expect(withParams('{{base}}/x?a=1&flag&e=#top', rows)).toEqual({
      url: '{{base}}/x?a=1&flag&e=#top',
      disabledParams: [{ key: 'b', value: '2', at: 1 }],
    });
    // Turned off: out of the URL, kept aside; the last one goes with the "?".
    expect(withParams('/x?a=1', [{ key: 'a', value: '1', enabled: false }])).toEqual({
      url: '/x',
      disabledParams: [{ key: 'a', value: '1', at: 0 }],
    });
    // What would split the query is escaped; variables and the rest stay as typed.
    expect(withParams('/x', [{ key: 'a&b=c', value: 'x&y#z {{v}}=w', enabled: true }]).url).toBe(
      '/x?a%26b%3Dc=x%26y%23z {{v}}=w',
    );
  });
});
