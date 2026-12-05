import { describe, expect, it } from 'vitest';
import { findNode, foldXml } from './xmlFold';
import par16 from './fixtures/row_par16.sqlplan?raw';

describe('foldXml', () => {
  it('gives each line the depth of its element in a three-level document', () => {
    const lines = foldXml('<a x="1"><b><c y="a>b"/></b><b>text</b></a>');
    expect(lines.map((l) => [l.depth, l.text])).toEqual([
      [0, '<a x="1">'],
      [1, '<b>'],
      [2, '<c y="a>b"/>'],
      [1, '</b>'],
      [1, '<b>'],
      [2, 'text'],
      [1, '</b>'],
      [0, '</a>'],
    ]);
    // A start tag knows its end line and every line its parent's.
    expect(lines[0].end).toBe(7);
    expect(lines[1].end).toBe(3);
    expect(lines[2].end).toBe(-1);
    expect(lines[2].parent).toBe(1);
    expect(lines[0].parent).toBe(-1);
  });
});

describe('findNode', () => {
  it('finds node 10 of row_par16', () => {
    const lines = foldXml(par16);
    const i = findNode(lines, 1, 10);
    expect(i).toBeGreaterThan(0);
    expect(lines[i].text.startsWith('<RelOp ')).toBe(true);
    expect(lines[i].text).toContain(' NodeId="10"');
  });

  it('finds a node in the statement asked for, since node ids restart in every statement', () => {
    const xml =
      '<ShowPlanXML><BatchSequence><Batch><Statements>' +
      '<StmtSimple StatementText="select 1 /* NodeId=&quot;1&quot; */" StatementId="1"><QueryPlan>' +
      '<RelOp NodeId="0" PhysicalOp="Compute Scalar"><RelOp NodeId="1" PhysicalOp="First"/></RelOp>' +
      '</QueryPlan></StmtSimple>' +
      '<StmtSimple StatementId="2"><QueryPlan>' +
      '<RelOp NodeId="0" PhysicalOp="Sort"><RelOp NodeId="1" PhysicalOp="Second"/></RelOp>' +
      '</QueryPlan></StmtSimple>' +
      '</Statements></Batch></BatchSequence></ShowPlanXML>';
    const lines = foldXml(xml);
    const first = findNode(lines, 1, 1);
    const second = findNode(lines, 2, 1);
    expect(lines[first].text).toContain('PhysicalOp="First"');
    expect(lines[second].text).toContain('PhysicalOp="Second"');
    expect(findNode(lines, 3, 1)).toBe(-1);
  });

  it('reads NodeId as an attribute, not as text inside another value', () => {
    // Well-formed XML: a value quoted with ' holds a literal NodeId="1".
    const xml =
      '<ShowPlanXML><StmtSimple StatementId="1"><QueryPlan>' +
      '<RelOp Note=\'copied from NodeId="1"\' NodeId="0" PhysicalOp="Sort"><RelOp NodeId="1" PhysicalOp="Scan"/></RelOp>' +
      '</QueryPlan></StmtSimple></ShowPlanXML>';
    const lines = foldXml(xml);
    expect(lines[findNode(lines, 1, 1)].text).toContain('PhysicalOp="Scan"');
    expect(lines[findNode(lines, 1, 0)].text).toContain('PhysicalOp="Sort"');
  });
});
