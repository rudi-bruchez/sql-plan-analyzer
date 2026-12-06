// The words of a plan list entry (spec 9.2), from the fields of PlanItem.

import { ms, planTypeWords } from './format';
import type { PlanItem } from './types';

/** What is wrong with an entry, or '' when nothing is. */
export function status(p: PlanItem): string {
  if (p.missing) return 'file missing';
  if (p.notLoaded) return 'not loaded (over the memory cap for held plans)';
  if (p.err) return p.err;
  return '';
}

/** Engine, plan type, statement count and duration; "no statement" for a plan that holds none. */
export function details(p: PlanItem): string {
  if (!p.planType) return !p.err && !p.notLoaded && p.statementCount === 0 ? 'no statement' : '';
  const parts = [p.engine === 'postgres' ? 'PostgreSQL' : 'SQL Server', planTypeWords(p.planType)];
  parts.push(`${p.statementCount} statement${p.statementCount === 1 ? '' : 's'}`);
  if (p.elapsedMs !== null) parts.push(ms(p.elapsedMs));
  return parts.join(', ');
}
