import { describe, expect, it } from 'vitest';
import { details, status } from './planList';
import { planTypeWords } from './format';
import type { PlanItem } from './types';

const item = (over: Partial<PlanItem>): PlanItem => ({
  id: '1', name: 'p.sqlplan', folder: '', path: '/d/p.sqlplan', size: 1, engine: 'sqlserver', err: '',
  changed: false, missing: false, notLoaded: false, planType: 'actual', statementCount: 1, elapsedMs: null,
  ...over,
});

describe('plan list entry', () => {
  it('says "no statement" for a loaded plan without statements', () => {
    expect(details(item({ planType: '', statementCount: 0 }))).toBe('no statement');
  });
  it('says nothing more for a broken, missing or not loaded plan without statements', () => {
    expect(details(item({ planType: '', statementCount: 0, err: 'bad' }))).toBe('');
    expect(details(item({ planType: '', statementCount: 0, notLoaded: true }))).toBe('');
    expect(status(item({ planType: '', statementCount: 0, err: 'bad' }))).toBe('bad');
  });
  it('describes a loaded plan', () => {
    expect(details(item({}))).toBe(`SQL Server, ${planTypeWords('actual')}, 1 statement`);
  });
});
