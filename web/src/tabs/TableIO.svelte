<script lang="ts">
  // Table I/O (spec 9.7): reads per object, added up by the server over the
  // operators and threads of an actual plan. Measured values.
  import TabGrid from '../components/TabGrid.svelte';
  import { TABLE_IO_COLUMNS, tableIORows } from '../lib/tabRows';
  import { statement } from '../lib/stores';

  const st = $derived($statement?.statement ?? null);
  const rows = $derived(st ? tableIORows(st) : []);
</script>

<div class="tab">
  <div class="note">Measured: the runtime counters of the actual plan, added up per object.</div>
  <TabGrid name="tableIo" {rows} columns={TABLE_IO_COLUMNS} defaultSort={{ key: 'logicalReads', dir: 'desc' }} />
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
