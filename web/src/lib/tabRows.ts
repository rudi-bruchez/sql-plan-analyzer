// Rows of the tabs that list what the server computed (spec 9.7): Query
// Columns, Join Diagram, Parameters, Expressions, Table I/O, Missing
// indexes and Analysis. Every value is a field of Statement.tabs,
// parameters, missingIndexes or findings (plan/model.go); this file only
// turns them into grid rows, lists joined as text.

import { estRowsOf } from './format';
import type { GridColumn } from './grid';
import type { Statement } from './types';

const list = (xs: string[]) => xs.join(', ');

export interface QueryColumnRow {
  key: string;
  nodeId: number;
  column: string;
  table: string;
  alias: string;
  index: string;
  fromLookup: boolean;
  estRows: number | null;
}

export function queryColumnRows(st: Statement): QueryColumnRow[] {
  return st.tabs.queryColumns.map((c, i) => ({
    key: String(i),
    nodeId: c.nodeId,
    column: c.column,
    table: c.table,
    alias: c.alias,
    index: c.index,
    fromLookup: c.fromLookup,
    estRows: estRowsOf(c),
  }));
}

export const QUERY_COLUMN_COLUMNS: GridColumn<QueryColumnRow>[] = [
  { key: 'nodeId', label: 'Node', format: 'id' },
  { key: 'column', label: 'Column', format: 'text' },
  { key: 'table', label: 'Table', format: 'text' },
  { key: 'alias', label: 'Alias', format: 'text' },
  { key: 'index', label: 'Index used', format: 'text', emphasis: true },
  { key: 'fromLookup', label: 'From a lookup', format: 'flag', emphasis: true },
  { key: 'estRows', label: 'Estimated rows', format: 'count', estimate: true },
];

export interface JoinRow {
  key: string;
  nodeId: number;
  left: string;
  leftColumn: string;
  joinKind: string;
  right: string;
  rightColumn: string;
}

export function joinRows(st: Statement): JoinRow[] {
  return st.tabs.joins.map((j, i) => ({
    key: String(i),
    nodeId: j.nodeId,
    left: j.leftInstance,
    leftColumn: j.leftColumn,
    joinKind: j.joinKind,
    right: j.rightInstance,
    rightColumn: j.rightColumn,
  }));
}

export const JOIN_COLUMNS: GridColumn<JoinRow>[] = [
  { key: 'left', label: 'Table', format: 'text' },
  { key: 'leftColumn', label: 'Column', format: 'text' },
  { key: 'joinKind', label: 'Joined by', format: 'text' },
  { key: 'right', label: 'Table', format: 'text' },
  { key: 'rightColumn', label: 'Column', format: 'text' },
  { key: 'nodeId', label: 'Join node', format: 'id' },
];

export interface ParameterRow {
  key: string;
  nodeId: null;
  name: string;
  type: string;
  compiled: string;
  runtime: string;
  differs: boolean;
}

export function parameterRows(st: Statement): ParameterRow[] {
  return st.parameters.map((p, i) => ({
    key: String(i),
    nodeId: null,
    name: p.name,
    type: p.type,
    compiled: p.compiled,
    runtime: p.runtime,
    differs: p.differs,
  }));
}

export const PARAMETER_COLUMNS: GridColumn<ParameterRow>[] = [
  { key: 'name', label: 'Parameter', format: 'text' },
  { key: 'type', label: 'Type', format: 'text' },
  { key: 'compiled', label: 'Compiled value', format: 'text' },
  { key: 'runtime', label: 'Runtime value', format: 'text' },
  { key: 'differs', label: 'Differs', format: 'flag', emphasis: true },
];

/** An estimated plan has only the compiled value (spec 9.7). */
export const ESTIMATED_PARAMETER_COLUMNS = ['name', 'type', 'compiled'];

export interface ExpressionRow {
  /** The position in Go's list: names are not unique (a name defined by two operators has two rows). */
  key: string;
  nodeId: number;
  name: string;
  text: string;
  references: string;
  referencedBy: string;
}

export function expressionRows(st: Statement): ExpressionRow[] {
  return st.tabs.expressions.map((e, i) => ({
    key: String(i),
    nodeId: e.nodeId,
    name: e.name,
    text: e.text,
    references: list(e.references),
    referencedBy: list(e.referencedBy),
  }));
}

export const EXPRESSION_COLUMNS: GridColumn<ExpressionRow>[] = [
  { key: 'name', label: 'Expression', format: 'text' },
  { key: 'nodeId', label: 'Defined by node', format: 'id' },
  { key: 'text', label: 'Scalar expression', format: 'text' },
  { key: 'references', label: 'References', format: 'text' },
  { key: 'referencedBy', label: 'Referenced by', format: 'text' },
];

export interface TableIORow {
  key: string;
  nodeId: null;
  object: string;
  logicalReads: number;
  physicalReads: number;
  readAheadReads: number;
  lobLogicalReads: number;
  segmentReads: number;
  segmentSkips: number;
}

export function tableIORows(st: Statement): TableIORow[] {
  return st.tabs.tableIo.map((t, i) => ({ key: String(i), nodeId: null, ...t }));
}

export const TABLE_IO_COLUMNS: GridColumn<TableIORow>[] = [
  { key: 'object', label: 'Object', format: 'text' },
  { key: 'logicalReads', label: 'Logical reads', format: 'count' },
  { key: 'physicalReads', label: 'Physical reads', format: 'count' },
  { key: 'readAheadReads', label: 'Read-ahead reads', format: 'count' },
  { key: 'lobLogicalReads', label: 'LOB logical reads', format: 'count' },
  { key: 'segmentReads', label: 'Segment reads', format: 'count' },
  { key: 'segmentSkips', label: 'Segment skips', format: 'count' },
];

export interface MissingIndexRow {
  key: string;
  nodeId: null;
  impact: number;
  table: string;
  equality: string;
  inequality: string;
  include: string;
}

export function missingIndexRows(st: Statement): MissingIndexRow[] {
  return st.missingIndexes.map((m, i) => ({
    key: String(i),
    nodeId: null,
    impact: m.impact,
    table: m.table,
    equality: list(m.equality),
    inequality: list(m.inequality),
    include: list(m.include),
  }));
}

export const MISSING_INDEX_COLUMNS: GridColumn<MissingIndexRow>[] = [
  {
    key: 'impact',
    label: 'Impact %',
    format: 'number',
    estimate: true,
    title: "The optimizer's estimate of the cost it would save, not a measurement",
  },
  { key: 'table', label: 'Table', format: 'text' },
  { key: 'equality', label: 'Equality columns', format: 'text' },
  { key: 'inequality', label: 'Inequality columns', format: 'text' },
  { key: 'include', label: 'Include columns', format: 'text' },
];

export interface FindingRow {
  key: string;
  /** The node the finding is about; null for the statement. */
  nodeId: number | null;
  /** The position in the server's order: by severity, then node, then rule. */
  order: number;
  severity: string;
  ruleId: string;
  message: string;
  explanation: string;
}

export function findingRows(st: Statement): FindingRow[] {
  return st.findings.map((f, i) => ({
    key: String(i),
    nodeId: f.nodeId >= 0 ? f.nodeId : null,
    order: i + 1,
    severity: f.severity,
    ruleId: f.ruleId,
    message: f.message,
    explanation: f.explanation,
  }));
}

export const FINDING_COLUMNS: GridColumn<FindingRow>[] = [
  { key: 'order', label: '#', format: 'id', title: 'By severity, critical first, as the server orders them' },
  { key: 'severity', label: 'Severity', format: 'text' },
  { key: 'nodeId', label: 'Node', format: 'id', title: 'Empty for the statement as a whole' },
  { key: 'ruleId', label: 'Rule', format: 'text' },
  { key: 'message', label: 'Finding', format: 'text' },
  { key: 'explanation', label: 'Why it matters', format: 'text' },
];

/**
 * The tabs that have something to show for a statement (spec 9.7): a tab
 * whose list from the server is empty is hidden.
 */
export function tabsWithContent(st: Statement | null): Set<string> {
  const out = new Set(['Overview', 'Top Ops', 'Plan Tree', 'Analysis', 'Text', 'XML']);
  if (!st) return out;
  if (st.tabs.queryColumns.length > 0) out.add('Columns');
  if (st.tabs.joinInstances.length > 0 || st.tabs.joins.length > 0) out.add('Joins');
  if (st.parameters.length > 0) out.add('Params');
  if (st.tabs.expressions.length > 0) out.add('Expressions');
  if (st.tabs.tableIo.length > 0) out.add('Table I/O');
  if (st.missingIndexes.length > 0) out.add('Missing indexes');
  return out;
}
