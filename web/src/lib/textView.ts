// The batch text of the Text tab and the query text window (spec 9.8),
// syntax colored, cut at the statement positions the server sent
// (StatementSummary textStart and textEnd). It only splits text; the page
// renders each piece as text in a span, never as markup.

import { tokenize, type TokenKind } from './sql';

export interface Piece {
  kind: TokenKind;
  text: string;
  /** The statement the piece belongs to, by index; null between statements. */
  statement: number | null;
}

export interface Span {
  index: number;
  textStart: number;
  textEnd: number;
}

/**
 * The text as colored pieces, each inside one statement or none: a token
 * that crosses a statement boundary is cut there. Spans with a negative
 * start (a statement not in the text) are left out.
 */
export function textPieces(text: string, spans: Span[]): Piece[] {
  const located = spans
    .filter((s) => s.textStart >= 0 && s.textEnd >= s.textStart)
    .sort((a, b) => a.textStart - b.textStart);
  const cuts: { at: number; statement: number | null }[] = [{ at: 0, statement: null }];
  for (const s of located) {
    cuts.push({ at: s.textStart, statement: s.index }, { at: s.textEnd, statement: null });
  }
  // Stable: at a shared position, the cut pushed last (the next statement's
  // start after the previous one's end) wins. Tokens come in order, so one
  // index moving forward over the cuts keeps this linear.
  cuts.sort((a, b) => a.at - b.at);
  const out: Piece[] = [];
  let ci = 0;
  let pos = 0;
  for (const t of tokenize(text)) {
    const end = pos + t.text.length;
    let from = pos;
    while (ci + 1 < cuts.length && cuts[ci + 1].at <= from) ci++;
    while (ci + 1 < cuts.length && cuts[ci + 1].at < end) {
      const at = cuts[ci + 1].at;
      if (at > from) {
        out.push({ kind: t.kind, text: text.slice(from, at), statement: cuts[ci].statement });
        from = at;
      }
      ci++;
      while (ci + 1 < cuts.length && cuts[ci + 1].at <= from) ci++;
    }
    out.push({ kind: t.kind, text: text.slice(from, end), statement: cuts[ci].statement });
    pos = end;
  }
  return out;
}
