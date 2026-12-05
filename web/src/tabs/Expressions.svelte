<script lang="ts">
  // Expressions (spec 9.7): every defined value, the operator that defines
  // it, the scalar expression in full, the expressions it references and
  // those that reference it (Statement.tabs.expressions, from Go). An Expr
  // link of the properties panel opens this tab on its expression.
  import TabGrid from '../components/TabGrid.svelte';
  import { EXPRESSION_COLUMNS, expressionRows, type ExpressionRow } from '../lib/tabRows';
  import { untrack } from 'svelte';
  import { currentPlanId, currentStatementIndex, selectedExpression, selectedNodeId, statement } from '../lib/stores';

  const st = $derived($statement?.statement ?? null);
  const rows = $derived(st ? expressionRows(st) : []);
  // The row asked for, while it is in this statement. A name can have
  // several rows (one per defining operator): the row clicked keeps the
  // selection, an Expr link selects the first row of its name.
  let clicked = $state<ExpressionRow | null>(null);
  // Row keys are positions: a row clicked in one statement means nothing in another.
  $effect(() => {
    void $currentPlanId;
    void $currentStatementIndex;
    untrack(() => (clicked = null));
  });
  const selectedKey = $derived.by(() => {
    if ($selectedExpression === null) return null;
    if (clicked && clicked.name === $selectedExpression && rows.some((r) => r.key === clicked!.key && r.name === clicked!.name)) {
      return clicked.key;
    }
    return rows.find((r) => r.name === $selectedExpression)?.key ?? null;
  });

  function select(r: ExpressionRow) {
    clicked = r;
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
