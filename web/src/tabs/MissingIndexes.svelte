<script lang="ts">
  // Missing indexes (spec 9.7): the optimizer's suggestions, shown as hints
  // about predicates the existing indexes do not serve. No index definition
  // is written anywhere, on purpose: the suggestion is a starting point to
  // weigh, not a statement to run.
  import TabGrid from '../components/TabGrid.svelte';
  import { MISSING_INDEX_COLUMNS, missingIndexRows } from '../lib/tabRows';
  import { statement } from '../lib/stores';

  const st = $derived($statement?.statement ?? null);
  const rows = $derived(st ? missingIndexRows(st) : []);
</script>

<div class="tab">
  <div class="why" role="note">
    Hints about predicates that no existing index serves, not indexes to create as they are. The optimizer proposes
    them while compiling this one query: it does not weigh the cost of maintaining an index on writes, nor its overlap
    with the indexes the table already has, and the impact is its own estimate, not a measurement.
  </div>
  <TabGrid name="missingIndexes" {rows} columns={MISSING_INDEX_COLUMNS} defaultSort={{ key: 'impact', dir: 'desc' }} />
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
