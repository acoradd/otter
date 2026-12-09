import { formatBody, formatJson } from './json-format';

describe('formatJson', () => {
  it('indents as written: digits and {{variables}} kept', () => {
    expect(
      formatJson(
        '{"id":{{id}},"big":12345678901234567890,"tags":[],"o":{ },"a":[1,"x, y",{"k":"{{v}}"}],"ok":true}',
      ),
    ).toBe(
      [
        '{',
        '  "id": {{id}},',
        '  "big": 12345678901234567890,',
        '  "tags": [],',
        '  "o": {},',
        '  "a": [',
        '    1,',
        '    "x, y",',
        '    {',
        '      "k": "{{v}}"',
        '    }',
        '  ],',
        '  "ok": true',
        '}',
      ].join('\n'),
    );
  });

  it('keeps escapes in strings, and formats again to the same text', () => {
    const once = formatJson('{"q":"say \\"hi\\" {x}","u":"\\u00e9"}')!;
    expect(once).toBe('{\n  "q": "say \\"hi\\" {x}",\n  "u": "\\u00e9"\n}');
    expect(formatJson(once)).toBe(once);
  });

  it('refuses what is not JSON', () => {
    for (const bad of ['{"a": 1', '{"a": "x}', '[1, 2}', '}', '{{a']) {
      expect(formatJson(bad)).toBeNull();
    }
  });
});

describe('formatBody', () => {
  it('formats JSON and XML, leaves the rest', () => {
    expect(formatBody('json', '[1,2]')).toBe('[\n  1,\n  2\n]');
    expect(formatBody('xml', '<a><b>{{v}}</b></a>')).toBe('<a>\n  <b>{{v}}</b>\n</a>');
    expect(formatBody('text', 'a b')).toBeNull();
    expect(formatBody('json', '  ')).toBeNull();
  });
});
