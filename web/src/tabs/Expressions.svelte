<script lang="ts">
  // Expressions (spec 9.7): every defined value, the operator that defines
  // it, the scalar expression in full, the expressions it references and
  // those that reference it (Statement.tabs.expressions, from Go). An Expr
  // link of the properties panel opens this tab on its expression.
  import TabGrid from '../components/TabGrid.svelte';
  import { EXPRESSION_COLUMNS, expressionRows, type ExpressionRow } from '../lib/tabRows';
  import { selectedExpression, selectedNodeId, statement } from '../lib/stores';

  const st = $derived($statement?.statement ?? null);
  const rows = $derived(st ? expressionRows(st) : []);
  // The row asked for, while it is in this statement.
  const selectedKey = $derived(
    $selectedExpression !== null && rows.some((r) => r.key === $selectedExpression) ? $selectedExpression : null,
  );

  function select(r: ExpressionRow) {
    selectedExpression.set(r.name);
    selectedNodeId.set(r.nodeId);
  }
</script>

<div class="tab">
  {#if $selectedExpression !== null && selectedKey === null && rows.length > 0}
    <div class="note">{$selectedExpression} is not defined in this statement.</div>
  {/if}
  <TabGrid name="expressions" {rows} columns={EXPRESSION_COLUMNS} {selectedKey} onselect={select} />
</div>

<style>
  .tab {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
    font-size: 0.8rem;
    gap: 0.2rem;
  }
  .note {
    color: var(--muted);
    font-size: 0.75rem;
  }
</style>
