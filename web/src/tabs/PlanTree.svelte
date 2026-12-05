<script lang="ts">
  // Plan Tree (spec 9.7): the operator columns as an indented, foldable
  // tree. Sorting orders the children of each node; a filter keeps the
  // matching rows and their ancestors. Highlighted: estimate errors beyond
  // the threshold (decided by the server), scans with a residual predicate
  // (the residual-scan finding of section 10) and lookups.
  import { untrack } from 'svelte';
  import Grid from '../components/Grid.svelte';
  import type { Dir } from '../lib/grid';
  import { currentPlanId, currentStatementIndex, selectedNodeId, setSetting, settings, statement } from '../lib/stores';
  import CostBasisChoice from '../components/CostBasisChoice.svelte';
  import {
    DEFAULT_ESTIMATED_COLUMNS,
    DEFAULT_OPERATOR_COLUMNS,
    OPERATOR_COLUMNS,
    residualScanIds,
    treeRows,
    DEFAULT_COST_BASIS,
    type CostBasis,
    type Row,
  } from '../lib/topops';

  const resp = $derived($statement);
  const st = $derived(resp?.statement ?? null);
  const actual = $derived(st?.type === 'actual');

  let collapsed = $state(new Set<number>());
  const basis = $derived((($settings.costBasis as CostBasis | undefined) ?? DEFAULT_COST_BASIS) as CostBasis);
  let sortKey = $state<string | null>(null);
  let dir = $state<Dir>('desc');
  let filters = $state<Record<string, string>>({});

  let shownKey = '';
  $effect(() => {
    const key = `${$currentPlanId}:${$currentStatementIndex}`;
    untrack(() => {
      if (key === shownKey) return;
      shownKey = key;
      collapsed = new Set();
      sortKey = null;
      filters = {};
    });
  });

  // A node selected elsewhere opens its folded ancestors.
  $effect(() => {
    const id = $selectedNodeId;
    untrack(() => {
      if (id === null || !st) return;
      const byId = new Map(st.nodes.map((n) => [n.id, n]));
      let changed = false;
      const next = new Set(collapsed);
      for (let p = byId.get(id)?.parentId ?? -1; p >= 0; p = byId.get(p)?.parentId ?? -1) {
        if (next.delete(p)) changed = true;
      }
      if (changed) collapsed = next;
    });
  });

  const rows = $derived(
    st
      ? treeRows(st, {
          collapsed,
          sortKey: sortKey as keyof Row | null,
          dir,
          filters,
          spillNodeIds: resp?.spillNodeIds ?? [],
          basis,
        })
      : [],
  );

  const errors = $derived(new Set([...(resp?.underestimatedNodeIds ?? []), ...(resp?.overestimatedNodeIds ?? [])]));
  const residual = $derived(residualScanIds(st?.findings ?? []));

  function rowClass(r: Row): string {
    if (r.nodeId === null) return '';
    const out: string[] = [];
    if (errors.has(r.nodeId)) out.push('est-error');
    if (residual.has(r.nodeId)) out.push('residual');
    if (r.lookup) out.push('lookup');
    return out.join(' ');
  }

  function toggle(id: number) {
    const next = new Set(collapsed);
    if (next.has(id)) next.delete(id);
    else next.add(id);
    collapsed = next;
  }
</script>

<div class="tree">
  {#if !st}
    <div class="note">No statement selected.</div>
  {:else if st.nodes.length === 0}
    <div class="note">This statement has no operator tree.</div>
  {:else}
    <div class="legend">
      {#if actual}<CostBasisChoice value={basis} onchange={(b) => setSetting('costBasis', b)} />{/if}
      <span><span class="mark err"></span>estimate off by a factor of 10 or more</span>
      <span><span class="mark res">A</span>scan with a residual predicate</span>
      <span><span class="mark lk">A</span>lookup</span>
      {#if sortKey}
        <button type="button" onclick={() => (sortKey = null)}>Plan order</button>
      {/if}
      {#if !actual}<span class="estimated">Estimated plan: costs are estimates, not measurements.</span>{/if}
    </div>
    <Grid
      name={actual ? 'planTree' : 'planTreeEstimated'}
      {rows}
      columns={OPERATOR_COLUMNS}
      defaultColumns={actual ? DEFAULT_OPERATOR_COLUMNS : DEFAULT_ESTIMATED_COLUMNS}
      {sortKey}
      {dir}
      {filters}
      tree
      {collapsed}
      ontoggle={toggle}
      {rowClass}
      onsort={(k, d) => {
        sortKey = k;
        dir = d;
      }}
      onfilter={(f) => (filters = f)}
      onselect={(r) => selectedNodeId.set(r.nodeId)}
    />
  {/if}
</div>

<style>
  .tree {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
    font-size: 0.8rem;
  }
  .legend {
    display: flex;
    gap: 0.9rem;
    align-items: center;
    flex-wrap: wrap;
    font-size: 0.75rem;
    color: var(--muted);
  }
  .mark {
    display: inline-block;
    width: 0.9rem;
    margin-right: 0.25rem;
    text-align: center;
  }
  .mark.err {
    height: 0.8rem;
    width: 3px;
    background: #d7301f;
  }
  .mark.res {
    color: var(--warn);
  }
  .mark.lk {
    text-decoration: underline dotted;
  }
  .note {
    color: var(--muted);
  }
  .estimated {
    color: var(--warn);
  }
</style>
