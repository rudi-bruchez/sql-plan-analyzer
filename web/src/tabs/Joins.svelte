<script lang="ts">
  // Join Diagram (spec 9.7): the table instances the plan reads and the
  // columns that join them, from the plan alone (Statement.tabs.joins and
  // joinInstances, from Go). An instance is its alias, or table#node when
  // the plan has no alias; selecting one selects the operator that reads it.
  import TabGrid from '../components/TabGrid.svelte';
  import { JOIN_COLUMNS, joinRows } from '../lib/tabRows';
  import { selectedNodeId, statement } from '../lib/stores';

  const st = $derived($statement?.statement ?? null);
  const instances = $derived(st?.tabs.joinInstances ?? []);
  const rows = $derived(st ? joinRows(st) : []);

  function select(r: { nodeId: number | null }) {
    if (r.nodeId !== null) selectedNodeId.set(r.nodeId);
  }
</script>

<div class="tab">
  <div class="instances" aria-label="Table instances">
    {#each instances as inst (inst.name)}
      <button
        type="button"
        class="instance"
        class:selected={inst.nodeId === $selectedNodeId}
        title="Read by node {inst.nodeId}"
        onclick={() => selectedNodeId.set(inst.nodeId)}
      >
        <span class="name">{inst.name}</span>
        {#if inst.table !== inst.name}<span class="table">{inst.table}</span>{/if}
      </button>
    {/each}
  </div>
  {#if rows.length === 0}
    <div class="note">The tables are read but not joined to one another.</div>
  {:else}
    <TabGrid name="joins" {rows} columns={JOIN_COLUMNS} onselect={select} />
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
  .instances {
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem;
  }
  .instance {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    border: 1px solid var(--border);
    border-radius: 3px;
    background: var(--panel);
    padding: 0.2rem 0.5rem;
    cursor: pointer;
  }
  .instance.selected {
    background: var(--selected);
    border-color: var(--accent);
  }
  .name {
    font-weight: 600;
  }
  .table {
    color: var(--muted);
    font-size: 0.72rem;
  }
</style>
