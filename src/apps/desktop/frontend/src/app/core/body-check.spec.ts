import { ResolvedVar, SourceKind } from '@bindings/internal/resolve';

import { checkBody, checkJson, checkXml } from './body-check';

const defined = (
  key: string,
  value: string,
  extra: Partial<ResolvedVar> = {},
): [string, ResolvedVar] => [
  key,
  {
    key,
    value,
    rawValue: value,
    source: { kind: SourceKind.SourceEnv },
    shadowed: [],
    secret: false,
    usedIn: [],
    computed: false,
    ...extra,
  },
];
const vars = new Map([
  defined('count', '12'),
  defined('name', 'Ada'),
  defined('quoted', 'say "hi"'),
  defined('obj', '{"a":1}'),
  defined('key', '"k"'),
  defined('$uuid', '{{$uuid}}', {
    source: { kind: SourceKind.SourceDynamic },
    computed: true,
    example: '00000000-0000-4000-8000-000000000000',
  }),
  defined('$timestamp', '{{$timestamp}}', {
    source: { kind: SourceKind.SourceDynamic },
    computed: true,
    example: '0',
  }),
  defined('tag', '<b>'),
  defined('amp', 'a & b'),
  defined('entity', 'a &amp; b'),
]);
const codes = (issues: { code: string; severity: string; offset: number }[]) =>
  issues.map((i) => `${i.severity[0]}:${i.code}@${i.offset}`);

describe('checkJson', () => {
  it.each([
    ['{"a": 1, "b": [true, null, -1.5e3, "x\\n"], "c": {}}'],
    ['  [ ]  '],
    [''],
    ['{"id": "{{$uuid}}", "at": {{$timestamp}}, "n": {{count}}, "o": {{obj}}}'],
    ['{{obj}}'],
    ['{ {{key}}: 1 }'],
    ['{"missing": {{nowhere}}}'], // defined nowhere: shown in red already
  ])('accepts %s', (text) => {
    expect(checkJson(text, vars)).toEqual([]);
  });

  it.each([
    ['{"a": 1,}', 'e:expectedKey@8'],
    ['{"a" 1}', 'e:expectedColon@5'],
    ['{"a": 1 "b": 2}', 'e:expectedCommaOrClose@8'],
    ['{"a": tru}', 'e:unexpected@6'],
    ['{"a": 01}', 'e:badNumber@6'],
    ['{"a": "x}', 'e:unclosedString@6'],
    ['{"a": "\\q"}', 'e:badEscape@7'],
    ['{"a": [1, 2}', 'e:expectedCommaOrClose@11'],
    ['{"a": 1', 'e:unclosed@0'],
    ['{} {}', 'e:trailing@3'],
    ['[,]', 'e:expectedValue@1'],
  ])('reports %s', (text, want) => {
    expect(codes(checkJson(text, vars))).toEqual([want]);
  });

  it('warns about variables whose value breaks the JSON', () => {
    expect(
      codes(checkJson('{"id": {{$uuid}}, "n": {{name}}, "s": "{{quoted}}", {{name}}: 1}', vars)),
    ).toEqual(['w:varNotJson@7', 'w:varNotJson@23', 'w:varBreaksString@39', 'w:varNotKey@52']);
  });
});

describe('checkXml', () => {
  it.each([
    [
      '<?xml version="1.0"?>\n<!-- c --><a x="1" y=\'{{name}}\'><b/>t &amp; {{count}}<![CDATA[<&>]]></a>',
    ],
    ['{{whole}}'],
    ['<a>{{entity}}</a>'],
  ])('accepts %s', (text) => {
    expect(checkXml(text, vars)).toEqual([]);
  });

  it.each([
    ['<a><b></a>', 'e:mismatchedTag@6'],
    ['<a>', 'e:unclosedTag@0'],
    ['<a></a><b/>', 'e:multipleRoots@7'],
    ['<a>x & y</a>', 'e:badEntity@5'],
    ['<a x=1/>', 'e:badAttribute@3'],
    ['text<a/>', 'e:textOutsideRoot@0'],
    ['<a><!-- x</a>', 'e:unclosed@3'],
  ])('reports %s', (text, want) => {
    expect(codes(checkXml(text, vars))).toEqual([want]);
  });

  it('warns about variables whose value breaks the XML', () => {
    expect(codes(checkXml('<a t="{{quoted}}">{{tag}} {{amp}}</a>', vars))).toEqual([
      'w:varBreaksXml@6',
      'w:varBreaksXml@18',
      'w:varBreaksXml@26',
    ]);
  });
});

it('checks only JSON and XML bodies', () => {
  expect(checkBody('text', '{oops', vars)).toEqual([]);
  expect(checkBody('json', '{oops', vars).length).toBe(1);
});
