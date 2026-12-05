import { expect, it } from 'vitest';
import { tokenize } from './sqlHighlight';

it('gives CONVERT_IMPLICIT as one function token', () => {
  const toks = tokenize('CONVERT_IMPLICIT(int,[t].[a],0)=[@p1]');
  expect(toks[0]).toEqual({ kind: 'function', text: 'CONVERT_IMPLICIT' });
});

it("gives 'a -- b' as one string token, not a comment", () => {
  const toks = tokenize("[c].[name]='a -- b' AND [x]=1");
  expect(toks.filter((t) => t.kind === 'string')).toEqual([{ kind: 'string', text: "'a -- b'" }]);
  expect(toks.some((t) => t.kind === 'comment')).toBe(false);
});

it('tells keywords, numbers, parameters and identifiers apart', () => {
  const kinds = (s: string) => tokenize(s).filter((t) => t.kind !== 'other').map((t) => [t.kind, t.text]);
  expect(kinds('[b].[pad] like N\'%x%\' AND [b].[grp]>=@lo OR 2.5 IS NULL -- end')).toEqual([
    ['ident', '[b]'],
    ['ident', '[pad]'],
    ['keyword', 'like'],
    ['string', "N'%x%'"],
    ['keyword', 'AND'],
    ['ident', '[b]'],
    ['ident', '[grp]'],
    ['param', '@lo'],
    ['keyword', 'OR'],
    ['number', '2.5'],
    ['keyword', 'IS'],
    ['keyword', 'NULL'],
    ['comment', '-- end'],
  ]);
});

it('gives back the text exactly when the tokens are joined', () => {
  for (const s of ["SELECT имя, 'it''s' FROM [dbo].[Клиенты] WHERE a = getdate() /* x", "'open", 'x\r\n  AND y']) {
    expect(tokenize(s).map((t) => t.text).join('')).toBe(s);
  }
});

it('reads unquoted non-ASCII names as identifiers', () => {
  expect(tokenize('имя = N\'é\'').filter((t) => t.kind !== 'other')).toEqual([
    { kind: 'ident', text: 'имя' },
    { kind: 'string', text: "N'é'" },
  ]);
});
