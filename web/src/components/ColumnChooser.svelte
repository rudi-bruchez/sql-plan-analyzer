<script lang="ts">
  // The column chooser of a grid (spec 9.7): every attribute of section 8.1
  // as a checkbox; the choice is saved in the settings, per grid.
  interface Props {
    columns: { key: string; label: string; estimate?: boolean; title?: string }[];
    visible: string[];
    defaults: string[];
    onchange: (keys: string[]) => void;
  }

  let { columns, visible, defaults, onchange }: Props = $props();
  let open = $state(false);

  function toggle(key: string, on: boolean) {
    // Kept in the order of the full column list.
    const next = new Set(visible);
    if (on) next.add(key);
    else next.delete(key);
    onchange(columns.map((c) => c.key).filter((k) => next.has(k)));
  }
</script>

<div class="chooser">
  <button type="button" onclick={() => (open = !open)} aria-expanded={open}>Columns ({visible.length}/{columns.length})</button>
  {#if open}
    <div class="menu" role="group" aria-label="Columns">
      <div class="actions">
        <button type="button" onclick={() => onchange(columns.map((c) => c.key))}>All</button>
        <button type="button" onclick={() => onchange([...defaults])}>Default</button>
        <button type="button" onclick={() => (open = false)}>Close</button>
      </div>
      {#each columns as c (c.key)}
        <label title={c.title ?? ''}>
          <input
            type="checkbox"
            checked={visible.includes(c.key)}
            onchange={(e) => toggle(c.key, (e.currentTarget as HTMLInputElement).checked)}
          />
          {c.label}{#if c.estimate}<span class="est"> (estimate)</span>{/if}
        </label>
      {/each}
    </div>
  {/if}
</div>

<style>
  .chooser {
    position: relative;
  }
  .menu {
    position: absolute;
    z-index: 10;
    top: 1.6rem;
    left: 0;
    max-height: 22rem;
    overflow: auto;
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: 4px;
    box-shadow: 0 2px 8px rgba(0, 0, 0, 0.25);
    padding: 0.3rem 0.5rem;
    min-width: 15rem;
  }
  .actions {
    display: flex;
    gap: 0.3rem;
    margin-bottom: 0.3rem;
  }
  label {
    display: flex;
    gap: 0.3rem;
    align-items: center;
    white-space: nowrap;
    padding: 0.05rem 0;
  }
  .est {
    color: var(--muted);
  }
</style>
