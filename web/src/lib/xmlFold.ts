// The XML tab (spec 9.7): the raw plan laid out one element per line, with
// the depth of each line for indenting and folding, and the line of an
// operator, to highlight the selected node. It only splits the text the
// server sent; the page shows each line as text, never as markup.

export interface Line {
  /** Nesting depth, 0 for the root element. */
  depth: number;
  /** A start, end or empty-element tag, a comment, or a run of text, trimmed. */
  text: string;
  /** For a start tag, the index of its end tag's line; -1 for any other line. */
  end: number;
  /** The index of the start tag of the enclosing element; -1 at the top. */
  parent: number;
}

/** The end of the tag that starts at i: the first > outside a quoted attribute value. */
function tagEnd(s: string, i: number): number {
  let quote = '';
  for (let k = i + 1; k < s.length; k++) {
    const c = s[k];
    if (quote) {
      if (c === quote) quote = '';
    } else if (c === '"' || c === "'") {
      quote = c;
    } else if (c === '>') {
      return k;
    }
  }
  return s.length - 1;
}

/** The end of a construct closed by a fixed string (comment, CDATA, processing instruction). */
function closedBy(s: string, i: number, close: string): number {
  const k = s.indexOf(close, i);
  return k < 0 ? s.length - 1 : k + close.length - 1;
}

/** Splits an XML document into lines: one per tag, comment or text run. */
export function foldXml(text: string): Line[] {
  const lines: Line[] = [];
  const open: number[] = [];
  const push = (t: string, end = -1) => {
    lines.push({ depth: open.length, text: t, end, parent: open.length ? open[open.length - 1] : -1 });
  };
  let i = 0;
  while (i < text.length) {
    const lt = text.indexOf('<', i);
    const stop = lt < 0 ? text.length : lt;
    const run = text.slice(i, stop).trim();
    if (run) push(run);
    if (lt < 0) break;
    let e: number;
    if (text.startsWith('<!--', lt)) e = closedBy(text, lt + 4, '-->');
    else if (text.startsWith('<![CDATA[', lt)) e = closedBy(text, lt + 9, ']]>');
    else if (text.startsWith('<?', lt)) e = closedBy(text, lt + 2, '?>');
    else e = tagEnd(text, lt);
    const tag = text.slice(lt, e + 1);
    if (tag.startsWith('</')) {
      const start = open.pop();
      push(tag);
      // push() after the pop already gives the end tag the start tag's depth and parent.
      if (start !== undefined) lines[start].end = lines.length - 1;
    } else if (tag.startsWith('<!') || tag.startsWith('<?') || tag.endsWith('/>')) {
      push(tag);
    } else {
      push(tag);
      open.push(lines.length - 1);
    }
    i = e + 1;
  }
  return lines;
}

/** The element name of a start or empty-element tag, or ''. */
function tagName(t: string): string {
  const m = /^<([\w:.-]+)/.exec(t);
  return m ? m[1] : '';
}

/**
 * The value of an attribute of a tag, or null. Values are read in order,
 * each quoted value consumed whole. In XML a value quoted with ' may hold a
 * literal " (and the reverse), so text like NodeId="1" can sit inside
 * another attribute's value; reading values in order does not take it for
 * the attribute itself, where a search of the tag text would.
 */
export function attribute(t: string, name: string): string | null {
  const re = /\s([\w:.-]+)\s*=\s*(?:"([^"]*)"|'([^']*)')/g;
  for (const m of t.matchAll(re)) {
    if (m[1] === name) return m[2] ?? m[3] ?? '';
  }
  return null;
}

/**
 * The line of the operator NodeId="nodeId" (a <RelOp> tag) of the statement
 * StatementId="statementId", or -1. Node ids restart in every statement, so
 * the search keeps to that statement's element and leaves out the
 * statements nested in it (the branches of a StmtCond).
 */
export function findNode(lines: Line[], statementId: number, nodeId: number): number {
  const stack: { end: number; id: number }[] = [];
  const want = String(nodeId);
  for (let i = 0; i < lines.length; i++) {
    while (stack.length && i > stack[stack.length - 1].end) stack.pop();
    const t = lines[i].text;
    if (t.charCodeAt(0) !== 60 || t.charCodeAt(1) === 47) continue;
    const name = tagName(t);
    if (name.startsWith('Stmt') && lines[i].end >= 0) {
      const id = attribute(t, 'StatementId');
      if (id !== null) stack.push({ end: lines[i].end, id: Number(id) });
      continue;
    }
    if (name === 'RelOp' && stack.length && stack[stack.length - 1].id === statementId && attribute(t, 'NodeId') === want) {
      return i;
    }
  }
  return -1;
}

/**
 * The indexes of the lines shown when the start tags in folded are folded:
 * a folded element shows its start line only.
 */
export function visibleLines(lines: Line[], folded: Set<number>): number[] {
  const out: number[] = [];
  for (let i = 0; i < lines.length; i++) {
    out.push(i);
    if (folded.has(i) && lines[i].end > i) i = lines[i].end;
  }
  return out;
}
