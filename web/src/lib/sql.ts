// A small T-SQL tokenizer for syntax coloring. It only splits text into
// tokens; the page renders each token as text in a span, never as markup.

export type TokenKind = 'keyword' | 'string' | 'comment' | 'number' | 'variable' | 'plain';

export interface Token {
  kind: TokenKind;
  text: string;
}

export const KEYWORDS = new Set(
  (
    'add all alter and any as asc begin between by case cast close commit convert count create cross current ' +
    'cursor deallocate declare default delete desc distinct drop else end exec execute exists fetch for from ' +
    'full go group having if in index inner insert into is join left like merge next not null of on open option ' +
    'or order outer over partition pivot primary procedure right rollback rows select set table then top ' +
    'transaction truncate union unpivot update use values view when where while with'
  ).split(' '),
);

const PATTERN =
  /(--[^\n]*|\/\*[\s\S]*?(?:\*\/|$))|(N?'(?:[^']|'')*'?)|(@@?[\w#$]+)|(\b\d+(?:\.\d+)?\b)|([A-Za-z_#][\w#$]*)|(\s+|[^\s\w@'-]+|.)/g;

/** Splits text into tokens; concatenated, they give back text exactly. */
export function tokenize(text: string): Token[] {
  const out: Token[] = [];
  for (const m of text.matchAll(PATTERN)) {
    let kind: TokenKind = 'plain';
    if (m[1]) kind = 'comment';
    else if (m[2]) kind = 'string';
    else if (m[3]) kind = 'variable';
    else if (m[4]) kind = 'number';
    else if (m[5] && KEYWORDS.has(m[5].toLowerCase())) kind = 'keyword';
    const last = out[out.length - 1];
    if (last && last.kind === kind && kind === 'plain') last.text += m[0];
    else out.push({ kind, text: m[0] });
  }
  return out;
}
