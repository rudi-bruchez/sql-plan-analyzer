<script lang="ts">
  // Parameters (spec 9.7): name, type, compiled value, runtime value, and a
  // mark when they differ (Go decides). An estimated plan has only the
  // compiled value, and the tab says so.
  import TabGrid from '../components/TabGrid.svelte';
  import { ESTIMATED_PARAMETER_COLUMNS, PARAMETER_COLUMNS, parameterRows, type ParameterRow } from '../lib/tabRows';
  import { statement } from '../lib/stores';

  const st = $derived($statement?.statement ?? null);
  const estimated = $derived(st?.type === 'estimated');
  const rows = $derived(st ? parameterRows(st) : []);
  const columns = $derived(
    estimated ? PARAMETER_COLUMNS.filter((c) => ESTIMATED_PARAMETER_COLUMNS.includes(c.key)) : PARAMETER_COLUMNS,
  );
</script>

<div class="tab">
  {#if estimated}
    <div class="why" role="note">
      Estimated plan: only the compiled value exists (the value the plan was compiled for). The runtime value is in
      an actual plan.
    </div>
  {/if}
  <TabGrid
    name={estimated ? 'parametersEstimated' : 'parameters'}
    {rows}
    {columns}
    rowClass={(r: ParameterRow) => (r.differs ? 'differs' : '')}
  />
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
  .why {
    padding: 0.25rem 0.4rem;
    border-left: 3px solid var(--warn);
    background: var(--panel);
    font-size: 0.75rem;
  }
</style>
