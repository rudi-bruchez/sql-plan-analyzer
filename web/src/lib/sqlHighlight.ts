// Syntax coloring of predicates and expressions in the properties panel
// (spec 9.5): literals, parameters, functions (CONVERT_IMPLICIT among them)
// and names get their own kind. It only splits text into tokens; the page
// renders each token as text in a span, never as markup.

import { KEYWORDS } from './sql';

export type TokenKind = 'keyword' | 'string' | 'number' | 'param' | 'ident' | 'comment' | 'function' | 'other';

export interface Token {
  kind: TokenKind;
  text: string;
}

// In order: comment, string (N'...' with doubled quotes), parameter or
// variable, number (decimal, exponent, or 0x), bracketed or quoted name,
// word (letters of any script: the u flag makes \p{L} work), then anything
// else one character at a time. A string is matched
// before a comment can start inside it, so 'a -- b' stays one string.
const PATTERN =
  /(--[^\n]*|\/\*[\s\S]*?(?:\*\/|$))|(N?'(?:[^']|'')*'?)|(@@?[\w#$]+)|(\b0x[0-9A-Fa-f]*|\b\d+(?:\.\d+)?(?:[eE][+-]?\d+)?\b)|(\[(?:[^\]]|\]\])*\]?|"(?:[^"]|"")*"?)|([\p{L}_#][\p{L}\p{N}_#$]*)|([\s\S])/gu;

/** Words that are functions even without a parenthesis after them. */
const FUNCTIONS = new Set(['convert_implicit', 'convert', 'cast', 'isnull', 'coalesce', 'getdate', 'getutcdate']);

/** Splits text into tokens; joined, they give back the text exactly. */
export function tokenize(sql: string): Token[] {
  const out: Token[] = [];
  for (const m of sql.matchAll(PATTERN)) {
    let kind: TokenKind = 'other';
    if (m[1]) kind = 'comment';
    else if (m[2]) kind = 'string';
    else if (m[3]) kind = 'param';
    else if (m[4]) kind = 'number';
    else if (m[5]) kind = 'ident';
    else if (m[6]) {
      const w = m[6].toLowerCase();
      const end = (m.index ?? 0) + m[6].length;
      const call = /^\s*\(/.test(sql.slice(end));
      if (FUNCTIONS.has(w) || (call && !KEYWORDS.has(w))) kind = 'function';
      else if (KEYWORDS.has(w)) kind = 'keyword';
      else kind = 'ident';
    }
    const last = out[out.length - 1];
    if (kind === 'other' && last?.kind === 'other') last.text += m[0];
    else out.push({ kind, text: m[0] });
  }
  return out;
}
