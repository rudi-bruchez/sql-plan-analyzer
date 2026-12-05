<script lang="ts">
  // The diagram, the properties of the selected operator and the tab area
  // (spec 9.1). The diagram and the tabs are arranged top and bottom
  // (default) or side by side; panels are resizable and collapsible, and
  // the arrangement and sizes are saved in the server's settings (9.2).
  import Diagram from './Diagram.svelte';
  import PlanTree from '../tabs/PlanTree.svelte';
  import TopOperations from '../tabs/TopOperations.svelte';
  import Overview from '../tabs/Overview.svelte';
  import QueryColumns from '../tabs/QueryColumns.svelte';
  import Joins from '../tabs/Joins.svelte';
  import Parameters from '../tabs/Parameters.svelte';
  import Expressions from '../tabs/Expressions.svelte';
  import TableIO from '../tabs/TableIO.svelte';
  import MissingIndexes from '../tabs/MissingIndexes.svelte';
  import Analysis from '../tabs/Analysis.svelte';
  import Text from '../tabs/Text.svelte';
  import Xml from '../tabs/Xml.svelte';
  import { tabsWithContent } from '../lib/tabRows';
  import Properties from './Properties.svelte';
  import { dragSize } from '../lib/resize';
  import { activeTab, pinnedNodeIds, selectedNodeId, setSetting, settings, statement } from '../lib/stores';

  const TABS = [
    'Overview',
    'Top Ops',
    'Plan Tree',
    'Columns',
    'Joins',
    'Params',
    'Expressions',
    'Table I/O',
    'Missing indexes',
    'Analysis',
    'Text',
    'XML',
  ];


  const DEFAULT_PROPS_WIDTH = 320;

  const side = $derived($settings.arrangement === 'side');
  const sizes = $derived($settings.sizes ?? {});
  const collapsed = $derived($settings.collapsed ?? {});
  const tabsSize = $derived(sizes[side ? 'tabsWidth' : 'tabsHeight'] ?? (side ? 520 : 260));
  const propsWidth = $derived(sizes.properties ?? DEFAULT_PROPS_WIDTH);

  const st = $derived($statement?.statement ?? null);
  // A tab without content for this statement is hidden (spec 9.7); when the
  // active one is hidden, the Overview takes its place.
  const withContent = $derived(tabsWithContent(st));
  const shownTabs = $derived(TABS.filter((t) => withContent.has(t)));
  $effect(() => {
    if (st && !withContent.has($activeTab)) activeTab.set('Overview');
  });
  const selected = $derived(st && $selectedNodeId !== null ? st.nodes.find((n) => n.id === $selectedNodeId) ?? null : null);
  // Pinned panels stay on their node; the selected node gets its own panel
  // unless it is pinned already.
  const pinned = $derived(st ? $pinnedNodeIds.filter((id) => st.nodes.some((n) => n.id === id)) : []);

  function toggleWide() {
    const half = Math.round(window.innerWidth / 2);
    setSize('properties', propsWidth >= half ? DEFAULT_PROPS_WIDTH : half);
  }

  function setSize(name: string, n: number) {
    setSetting('sizes', { ...($settings.sizes ?? {}), [name]: n });
  }

  function toggle(name: string) {
    setSetting('collapsed', { ...($settings.collapsed ?? {}), [name]: !collapsed[name] });
  }

  function toggleArrangement() {
    setSetting('arrangement', side ? 'stacked' : 'side');
  }
</script>

<div
  class="panels"
  class:side
  style:grid-template-rows={side ? 'minmax(0, 1fr)' : `minmax(0, 1fr) 6px ${collapsed.tabs ? '2rem' : tabsSize + 'px'}`}
  style:grid-template-columns={side ? `minmax(0, 1fr) 6px ${collapsed.tabs ? '2rem' : tabsSize + 'px'}` : 'minmax(0, 1fr)'}
>
  <div
    class="upper"
    style:grid-template-columns={`minmax(0, 1fr) 6px ${collapsed.properties ? '2rem' : propsWidth + 'px'}`}
  >
    <section class="diagram" aria-label="Plan diagram">
      <div class="bar">
        <span class="title">Diagram</span>
        <button type="button" class="arrangement" onclick={toggleArrangement} title="Arrange the diagram and the tabs">
          {side ? 'Tabs below' : 'Tabs beside'}
        </button>
      </div>
      <Diagram />
    </section>
    <div
      class="splitter v"
      role="separator"
      aria-orientation="vertical"
      onpointerdown={(e) => dragSize(e, 'x', propsWidth, -1, 160, (n) => setSize('properties', n))}
    ></div>
    <section class="properties" class:collapsed={collapsed.properties} aria-label="Properties">
      <div class="bar">
        <button type="button" class="collapse" onclick={() => toggle('properties')} title="Collapse or expand">
          {collapsed.properties ? '◂' : '▸'}
        </button>
        {#if !collapsed.properties}
          <span class="title">Properties</span>
          <button type="button" class="arrangement" onclick={toggleWide} title="Widen to half the screen, or back">
            {propsWidth >= Math.round(window.innerWidth / 2) ? 'Narrow' : 'Widen'}
          </button>
        {/if}
      </div>
      {#if !collapsed.properties}
        <div class="propsbody">
          {#each pinned as id (id)}
            <Properties nodeId={id} pinned />
          {/each}
          {#if selected && !pinned.includes(selected.id)}
            <Properties nodeId={selected.id} />
          {:else if !selected && pinned.length === 0}
            <div class="body placeholder">Select an operator.</div>
          {/if}
        </div>
      {/if}
    </section>
  </div>
  <div
    class="splitter"
    class:v={side}
    class:h={!side}
    role="separator"
    aria-orientation={side ? 'vertical' : 'horizontal'}
    onpointerdown={(e) =>
      dragSize(e, side ? 'x' : 'y', tabsSize, -1, 120, (n) => setSize(side ? 'tabsWidth' : 'tabsHeight', n))}
  ></div>
  <section class="tabs" class:collapsed={collapsed.tabs} aria-label="Tabs">
    <div class="bar tabbar" role="tablist">
      <button type="button" class="collapse" onclick={() => toggle('tabs')} title="Collapse or expand">
        {collapsed.tabs ? (side ? '◂' : '▴') : side ? '▸' : '▾'}
      </button>
      {#if !collapsed.tabs}
        {#each shownTabs as t (t)}
          <button type="button" role="tab" class="tab" class:active={t === $activeTab} aria-selected={t === $activeTab} onclick={() => activeTab.set(t)}>
            {t === 'Top Ops' && st && st.type !== 'actual' ? 'Top Ops (estimated)' : t}
          </button>
        {/each}
      {/if}
    </div>
    {#if !collapsed.tabs}
      {#if $activeTab === 'Overview'}
        <div class="body"><Overview /></div>
      {:else if $activeTab === 'Top Ops'}
        <div class="body"><TopOperations /></div>
      {:else if $activeTab === 'Plan Tree'}
        <div class="body"><PlanTree /></div>
      {:else if $activeTab === 'Columns'}
        <div class="body"><QueryColumns /></div>
      {:else if $activeTab === 'Joins'}
        <div class="body"><Joins /></div>
      {:else if $activeTab === 'Params'}
        <div class="body"><Parameters /></div>
      {:else if $activeTab === 'Expressions'}
        <div class="body"><Expressions /></div>
      {:else if $activeTab === 'Table I/O'}
        <div class="body"><TableIO /></div>
      {:else if $activeTab === 'Missing indexes'}
        <div class="body"><MissingIndexes /></div>
      {:else if $activeTab === 'Analysis'}
        <div class="body"><Analysis /></div>
      {:else if $activeTab === 'Text'}
        <div class="body"><Text /></div>
      {:else if $activeTab === 'XML'}
        <div class="body"><Xml /></div>
      {/if}
    {/if}
  </section>
</div>

<style>
  .panels {
    display: grid;
    height: 100%;
    min-height: 0;
    min-width: 0;
  }
  .upper {
    display: grid;
    grid-template-rows: minmax(0, 1fr);
    min-height: 0;
    min-width: 0;
  }
  section {
    display: flex;
    flex-direction: column;
    min-height: 0;
    min-width: 0;
    overflow: hidden;
    background: var(--bg);
  }
  .bar {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    padding: 0.2rem 0.4rem;
    border-bottom: 1px solid var(--border);
    background: var(--panel);
    font-size: 0.8rem;
    min-height: 1.6rem;
    flex-wrap: wrap;
  }
  .title {
    font-weight: 600;
    color: var(--muted);
  }
  .arrangement {
    margin-left: auto;
  }
  .body {
    flex: 1;
    overflow: auto;
    padding: 0.5rem;
  }
  .propsbody {
    flex: 1;
    display: flex;
    min-height: 0;
    min-width: 0;
  }
  .placeholder {
    color: var(--muted);
    font-size: 0.85rem;
  }
  .collapse {
    background: none;
    border: none;
    color: inherit;
    cursor: pointer;
    padding: 0 0.2rem;
  }
  .tab {
    background: none;
    border: none;
    border-bottom: 2px solid transparent;
    color: inherit;
    font: inherit;
    padding: 0.15rem 0.4rem;
    cursor: pointer;
  }
  .tab.active {
    border-bottom-color: var(--accent);
    font-weight: 600;
  }
  .splitter {
    background: var(--border);
  }
  .splitter.v {
    cursor: col-resize;
  }
  .splitter.h {
    cursor: row-resize;
  }
  .splitter:hover {
    background: var(--accent);
  }
</style>
