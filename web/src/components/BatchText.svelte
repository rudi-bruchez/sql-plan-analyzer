<script lang="ts">
  // The batch text (spec 9.7 Text tab, 9.8 query text window): syntax
  // colored, each statement marked and clickable, the selected one
  // highlighted; where the text comes from; the truncation banner; the
  // statements the companion file did not match, with the plan's text; and
  // the attributes that identify the selected statement's text elsewhere.
  // Positions, sources and marks all come from the server's summary.
  import { untrack } from 'svelte';
  import { textPieces } from '../lib/textView';
  import { tokenize } from '../lib/sql';
  import type { PlanSummary } from '../lib/types';

  interface Props {
    text: string;
    summary: PlanSummary;
    selected: number | null;
    onpick: (index: number) => void;
  }

  let { text, summary, selected, onpick }: Props = $props();

  const pieces = $derived(textPieces(text, summary.statements));
  const truncated = $derived(summary.statements.filter((s) => s.textTruncated));
  const outside = $derived(summary.statements.filter((s) => s.textStart < 0 && s.planText !== ''));
  const current = $derived(summary.statements.find((s) => s.index === selected) ?? null);
  const companionFile = $derived(summary.name.replace(/\.[^.]*$/, '') + '.sql');
  const identifiers = $derived(
    current
      ? (
          [
            ['QueryHash', current.queryHash],
            ['StatementSqlHandle', current.statementSqlHandle],
            ['ParentObjectId', current.parentObjectId],
            ['DatabaseContextSettingsId', current.databaseContextSettingsId],
          ] as const
        ).filter(([, v]) => v !== '')
      : [],
  );

  // The selected statement scrolls into view.
  let body: HTMLElement | undefined = $state();
  $effect(() => {
    void selected;
    void text;
    untrack(() => queueMicrotask(() => body?.querySelector('.sel')?.scrollIntoView({ block: 'nearest' })));
  });
</script>

<div class="batch">
  <div class="source">
    {#if summary.textSource === 'companion'}
      Text from the companion file <code>{companionFile}</code>, not from the plan.
    {:else}
      Text from the plan.
    {/if}
  </div>
  {#each truncated as s (s.index)}
    <div class="banner" role="note">
      Statement {s.index + 1}: text probably truncated by SQL Server (3,999 characters or more); SQL Server cuts the
      text of a long statement without saying so. A <code>.sql</code> file of the same name next to the plan gives the
      full text.
    </div>
  {/each}
  {#if identifiers.length > 0 && current}
    <div class="ids">
      <span class="k">Statement {current.index + 1}</span>
      {#each identifiers as [k, v] (k)}
        <span class="id"><span class="k">{k}</span> <code>{v}</code></span>
      {/each}
    </div>
  {:else if current}
    <div class="ids"><span class="k">Statement {current.index + 1}: the plan has no attribute that identifies its text elsewhere.</span></div>
  {/if}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <pre class="sql" bind:this={body}>{#each pieces as p, i (i)}<span
        class={p.kind}
        class:stmt={p.statement !== null}
        class:sel={p.statement !== null && p.statement === selected}
        title={p.statement !== null ? `Statement ${p.statement + 1}: click to open its plan` : undefined}
        onclick={() => p.statement !== null && onpick(p.statement)}>{p.text}</span
      >{/each}</pre>
  {#each outside as s (s.index)}
    <section class="outside" class:sel={s.index === selected}>
      <div class="head">
        <button type="button" class="link" onclick={() => onpick(s.index)}>Statement {s.index + 1}</button>
        {#if summary.textSource === 'companion'}
          not matched to the companion file, shown with the plan's text{s.textTruncated ? ', probably truncated' : ''}.
        {:else}
          the plan's text.
        {/if}
      </div>
      <pre class="sql">{#each tokenize(s.planText) as t, i (i)}<span class={t.kind}>{t.text}</span>{/each}</pre>
    </section>
  {/each}
</div>

<style>
  .batch {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
    min-height: 0;
    font-size: 0.8rem;
  }
  .source,
  .k {
    color: var(--muted);
  }
  .banner {
    padding: 0.25rem 0.5rem;
    border-left: 3px solid var(--warn);
    background: var(--panel);
    color: var(--warn);
  }
  .ids {
    display: flex;
    flex-wrap: wrap;
    gap: 0.3rem 1rem;
    font-size: 0.75rem;
  }
  .id code {
    user-select: all;
  }
  code,
  .sql {
    font-family: var(--mono);
  }
  .sql {
    margin: 0;
    padding: 0.4rem 0.5rem;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    border: 1px solid var(--border-faint);
  }
  .stmt {
    cursor: pointer;
  }
  .stmt:hover {
    background: var(--hover);
  }
  .sel {
    background: var(--selected);
  }
  .outside {
    border-left: 3px solid var(--warn);
    padding-left: 0.4rem;
  }
  .outside .head {
    color: var(--warn);
  }
  .link {
    background: none;
    border: none;
    color: var(--accent);
    cursor: pointer;
    text-decoration: underline;
    padding: 0;
  }
  .keyword {
    color: var(--sql-keyword);
    font-weight: 600;
  }
  .string {
    color: var(--sql-string);
  }
  .comment {
    color: var(--sql-comment);
    font-style: italic;
  }
  .number {
    color: var(--sql-number);
  }
  .variable {
    color: var(--sql-variable);
  }
</style>
