import { fromBulk, toBulk } from './bulk';

describe('bulk edit', () => {
  it('writes one row per line, disabled ones commented', () => {
    expect(
      toBulk([
        { key: 'Accept', value: 'application/json', enabled: true },
        { key: 'X-Debug', value: 'true', enabled: false },
        { key: '', value: '', enabled: true },
      ]),
    ).toBe('Accept: application/json\n// X-Debug: true');
  });

  it('reads lines back: the value after the first colon, blank lines skipped', () => {
    expect(
      fromBulk('Authorization: Bearer a:b\n\n  // X-Off:1\nX-Empty\n  url : https://x.test/a '),
    ).toEqual([
      { key: 'Authorization', value: 'Bearer a:b', enabled: true },
      { key: 'X-Off', value: '1', enabled: false },
      { key: 'X-Empty', value: '', enabled: true },
      { key: 'url', value: 'https://x.test/a', enabled: true },
    ]);
  });
});
