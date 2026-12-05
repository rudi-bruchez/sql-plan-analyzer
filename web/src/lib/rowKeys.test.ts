import { describe, expect, it } from 'vitest';
import {
  expressionRows,
  findingRows,
  joinRows,
  missingIndexRows,
  parameterRows,
  queryColumnRows,
  tableIORows,
} from './tabRows';
import { operatorRows, segmentRows, treeRows } from './topops';
import type { Plan, Statement } from './types';

// Every grid is an each block keyed by row.key: a duplicate key throws
// each_key_duplicate in Svelte 5, in production too. Every row builder, on
// every statement of every fixture, must give unique keys.
// columnstore_index_merge defines Action1007 twice in one statement.
const fixtures = import.meta.glob<{ default: Plan }>('./fixtures/*.json', { eager: true });

const builders: Record<string, (st: Statement) => { key: string }[]> = {
  queryColumns: queryColumnRows,
  joins: joinRows,
  parameters: parameterRows,
  expressions: expressionRows,
  tableIo: tableIORows,
  missingIndexes: missingIndexRows,
  findings: findingRows,
  operators: (st) => operatorRows(st),
  segments: (st) => segmentRows(st),
  tree: (st) => treeRows(st),
};

describe('row keys', () => {
  it('covers the fixture with a duplicate expression name', () => {
    expect(Object.keys(fixtures)).toContain('./fixtures/columnstore_index_merge.json');
  });

  for (const [file, mod] of Object.entries(fixtures)) {
    it(`are unique in every grid of ${file}`, () => {
      for (const st of mod.default.statements) {
        for (const [name, build] of Object.entries(builders)) {
          const keys = build(st).map((r) => r.key);
          expect(new Set(keys).size, `${name}, statement ${st.index}`).toBe(keys.length);
        }
      }
    });
  }
});
