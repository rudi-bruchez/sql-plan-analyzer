import { expect, it } from 'vitest';
import { textPieces } from './textView';

it('cuts the text at the statement positions, a token crossing one included', () => {
  const text = 'SELECT 1;\n\nSELECT 2';
  const pieces = textPieces(text, [
    { index: 0, textStart: 0, textEnd: 8 },
    { index: 1, textStart: 11, textEnd: 19 },
  ]);
  expect(pieces.map((p) => p.text).join('')).toBe(text);
  expect(pieces.filter((p) => p.statement === 0).map((p) => p.text).join('')).toBe('SELECT 1');
  expect(pieces.filter((p) => p.statement === 1).map((p) => p.text).join('')).toBe('SELECT 2');
  expect(pieces.find((p) => p.text === 'SELECT' && p.statement === 1)?.kind).toBe('keyword');

  // The number 12 is one token; the statement ends after its first digit.
  const cut = textPieces('SELECT 12', [{ index: 0, textStart: 0, textEnd: 8 }]);
  expect(cut.slice(-2)).toEqual([
    { kind: 'number', text: '1', statement: 0 },
    { kind: 'number', text: '2', statement: null },
  ]);
});

it('stays linear on a script of 20,000 statements, each in its place', () => {
  const n = 20000;
  const parts: string[] = [];
  const spans = [];
  let at = 0;
  for (let i = 0; i < n; i++) {
    const s = `SELECT ${i}`;
    spans.push({ index: i, textStart: at, textEnd: at + s.length });
    parts.push(s);
    at += s.length + 2;
  }
  const text = parts.join(';\n');
  const t0 = performance.now();
  const pieces = textPieces(text, spans);
  const took = performance.now() - t0;
  expect(pieces.map((p) => p.text).join('')).toBe(text);
  const byStatement = new Map<number, string>();
  for (const p of pieces) if (p.statement !== null) byStatement.set(p.statement, (byStatement.get(p.statement) ?? '') + p.text);
  expect(byStatement.size).toBe(n);
  expect(byStatement.get(12345)).toBe('SELECT 12345');
  expect(took).toBeLessThan(1000);
});

it('leaves out a statement that is not in the text', () => {
  const pieces = textPieces('SELECT 1', [{ index: 3, textStart: -1, textEnd: -1 }]);
  expect(pieces.every((p) => p.statement === null)).toBe(true);
});
