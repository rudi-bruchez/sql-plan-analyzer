<script lang="ts">
  // The basis of the "Actual %" column (spec 8.1.5): CPU, I/O, or the mean
  // of the two, chosen by the reader as in Plan Explorer; saved in the
  // settings and shared by Top Operations and Plan Tree.
  import type { CostBasis } from '../lib/topops';

  interface Props {
    value: CostBasis;
    onchange: (b: CostBasis) => void;
  }

  let { value, onchange }: Props = $props();
</script>

<label class="basis" title="Basis of the Actual % column: a measured share of the statement">
  Actual % on
  <select {value} onchange={(e) => onchange((e.currentTarget as HTMLSelectElement).value as CostBasis)}>
    <option value="combined">CPU and I/O</option>
    <option value="cpu">CPU</option>
    <option value="io">I/O</option>
  </select>
</label>

<style>
  .basis {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    font-size: 0.75rem;
  }
  select {
    font: inherit;
  }
</style>
