<script lang="ts">
  import { onMount } from 'svelte';
  import { api, events } from './lib/api';
  import type { PlanItem } from './lib/types';

  let plans: PlanItem[] = $state([]);
  let error = $state('');

  async function refresh() {
    try {
      plans = await api<PlanItem[]>('/api/v1/plans');
      error = '';
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
  }

  onMount(() => {
    refresh();
    return events(refresh);
  });
</script>

<main>
  <h1>sql-plan-analyzer</h1>
  {#if error}
    <p class="error">{error}</p>
  {:else}
    <ul>
      {#each plans as p (p.id)}
        <li>{p.name}</li>
      {/each}
    </ul>
  {/if}
</main>

<style>
  main {
    font-family: system-ui, sans-serif;
    padding: 1rem;
  }
  .error {
    color: #b00020;
  }
</style>
