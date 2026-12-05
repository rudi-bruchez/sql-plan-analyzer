<script lang="ts">
  // Query Columns (spec 9.7): each column the query reads, the operator
  // that reads it, the index used, whether it comes from a lookup, and the
  // estimated rows (Statement.tabs.queryColumns, from Go). Sorted by node so
  // that the columns of one operator stay together; lookups and indexes
  // used are emphasized.
  import TabGrid from '../components/TabGrid.svelte';
  import { QUERY_COLUMN_COLUMNS, queryColumnRows, type QueryColumnRow } from '../lib/tabRows';
  import { selectedNodeId, statement } from '../lib/stores';

  const st = $derived($statement?.statement ?? null);
  const rows = $derived(st ? queryColumnRows(st) : []);

  function select(r: { nodeId: number | null }) {
    if (r.nodeId !== null) selectedNodeId.set(r.nodeId);
  }
</script>

<div class="tab">
  <div class="note">Estimated rows are the optimizer's estimates, not measurements.</div>
  <TabGrid
    name="queryColumns"
    {rows}
    columns={QUERY_COLUMN_COLUMNS}
    defaultSort={{ key: 'nodeId', dir: 'asc' }}
    rowClass={(r: QueryColumnRow) => (r.fromLookup ? 'lookup' : '')}
    onselect={select}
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
  .note {
    color: var(--muted);
    font-size: 0.75rem;
  }
</style>
