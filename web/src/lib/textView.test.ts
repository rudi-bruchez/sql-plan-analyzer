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

it('leaves out a statement that is not in the text', () => {
  const pieces = textPieces('SELECT 1', [{ index: 3, textStart: -1, textEnd: -1 }]);
  expect(pieces.every((p) => p.statement === null)).toBe(true);
});
