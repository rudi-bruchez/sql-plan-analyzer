<script lang="ts" generics="R extends GridRow">
  // A Grid with its own sort and filters, reset when another statement is
  // shown: the grid of the tabs that list what the server computed (Query
  // Columns, Joins, Parameters, Expressions, Table I/O, Missing indexes,
  // Analysis). Rows are sorted and filtered here, never computed.
  import { untrack } from 'svelte';
  import Grid from './Grid.svelte';
  import { filterRows, sortRows, type Dir, type GridColumn, type GridRow } from '../lib/grid';
  import { currentPlanId, currentStatementIndex } from '../lib/stores';

  interface Props {
    name: string;
    rows: R[];
    columns: GridColumn<R>[];
    defaultColumns?: string[];
    /** The initial sort; null keeps the server's order. */
    defaultSort?: { key: keyof R & string; dir: Dir } | null;
    onselect?: (row: R) => void;
    rowClass?: (row: R) => string;
    selectedKey?: string | null;
  }

  let {
    name,
    rows,
    columns,
    defaultColumns = columns.map((c) => c.key),
    defaultSort = null,
    onselect = () => {},
    rowClass = () => '',
    selectedKey = null,
  }: Props = $props();

  let sortKey = $state<string | null>(null);
  let dir = $state<Dir>('desc');
  let filters = $state<Record<string, string>>({});

  let shownKey = '';
  $effect(() => {
    const key = `${$currentPlanId}:${$currentStatementIndex}`;
    untrack(() => {
      if (key === shownKey) return;
      shownKey = key;
      sortKey = defaultSort?.key ?? null;
      dir = defaultSort?.dir ?? 'desc';
      filters = {};
    });
  });

  const shown = $derived.by(() => {
    const kept = filterRows(rows, filters);
    return sortKey ? sortRows(kept, sortKey as keyof R, dir) : kept;
  });
</script>

<Grid
  {name}
  rows={shown}
  {columns}
  {defaultColumns}
  {sortKey}
  {dir}
  {filters}
  {selectedKey}
  {rowClass}
  onsort={(k, d) => {
    sortKey = k;
    dir = d;
  }}
  onfilter={(f) => (filters = f)}
  {onselect}
/>
