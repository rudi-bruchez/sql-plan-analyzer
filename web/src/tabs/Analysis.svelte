<script lang="ts">
  // Analysis (spec 9.7): the rule findings of section 10, in the server's
  // order (by severity, critical first), each linked to its node.
  import TabGrid from '../components/TabGrid.svelte';
  import { FINDING_COLUMNS, findingRows, type FindingRow } from '../lib/tabRows';
  import { selectedNodeId, statement } from '../lib/stores';

  const st = $derived($statement?.statement ?? null);
  const rows = $derived(st ? findingRows(st) : []);

  function select(r: { nodeId: number | null }) {
    if (r.nodeId !== null) selectedNodeId.set(r.nodeId);
  }
</script>

<div class="tab">
  {#if !st}
    <div class="note">No statement selected.</div>
  {:else if rows.length === 0}
    <div class="note">No rule found anything to report on this statement.</div>
  {:else}
    <TabGrid
      name="findings"
      {rows}
      columns={FINDING_COLUMNS}
      rowClass={(r: FindingRow) => 'severity-' + r.severity}
      onselect={select}
    />
  {/if}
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
