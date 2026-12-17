<script lang="ts">
  // A sidebar field of a pull request (Reviewers, Assignees, Labels, Milestone): the current
  // values as chips, and a filterable checklist to change them.
  import { labelColors } from "../git/pullRequests";

  export interface PickerOption {
    value: string;
    label: string;
    hint?: string;
    color?: string; // label color, hex without '#'
  }

  interface Props {
    title: string;
    options: PickerOption[];
    selected: string[];
    /** Only one value (milestone); picking another replaces it. */
    single?: boolean;
    disabled?: boolean;
    emptyText?: string;
    /** Shown as a quick action when not selected yet, e.g. "assign yourself". */
    quick?: { label: string; value: string };
    onchange: (next: string[]) => void;
  }

  let {
    title,
    options,
    selected,
    single = false,
    disabled = false,
    emptyText = "None",
    quick,
    onchange,
  }: Props = $props();

  let open = $state(false);
  let filter = $state("");
  let draft = $state<string[]>([]);
  let root = $state<HTMLDivElement | null>(null);
  let filterInput = $state<HTMLInputElement | null>(null);

  const byValue = $derived(new Map(options.map((o) => [o.value.toLowerCase(), o])));
  const shown = $derived.by(() => {
    const q = filter.trim().toLowerCase();
    const list = q
      ? options.filter(
          (o) => o.label.toLowerCase().includes(q) || (o.hint ?? "").toLowerCase().includes(q),
        )
      : options;
    return list.slice(0, 200);
  });

  function isOn(v: string): boolean {
    return draft.some((d) => d.toLowerCase() === v.toLowerCase());
  }

  function toggleOpen() {
    if (disabled) return;
    if (open) {
      commit();
      return;
    }
    draft = [...selected];
    filter = "";
    open = true;
    queueMicrotask(() => filterInput?.focus());
  }

  function toggle(v: string) {
    if (single) {
      draft = isOn(v) ? [] : [v];
      commit();
      return;
    }
    draft = isOn(v) ? draft.filter((d) => d.toLowerCase() !== v.toLowerCase()) : [...draft, v];
  }

  function commit() {
    open = false;
    const before = selected
      .map((s) => s.toLowerCase())
      .sort()
      .join("\n");
    const after = draft
      .map((s) => s.toLowerCase())
      .sort()
      .join("\n");
    if (before !== after) onchange([...draft]);
  }

  function onWindowDown(e: MouseEvent) {
    if (open && root && !root.contains(e.target as Node)) commit();
  }

  function onKey(e: KeyboardEvent) {
    if (e.key === "Escape") {
      e.stopPropagation();
      open = false; // Escape drops the changes
    } else if (e.key === "Enter") {
      e.preventDefault();
      if (shown.length === 1) toggle(shown[0].value);
      else commit();
    }
  }
</script>

<svelte:window onmousedown={onWindowDown} />

<div class="picker" bind:this={root}>
  <button type="button" class="head" {disabled} onclick={toggleOpen} title="Edit {title}">
    <span>{title}</span>
    <span class="gear" aria-hidden="true">✎</span>
  </button>
  <div class="values">
    {#each selected as v (v)}
      {@const o = byValue.get(v.toLowerCase())}
      {#if o?.color !== undefined}
        {@const c = labelColors(o.color)}
        <span class="label" style:background={c.bg} style:color={c.fg} title={o.hint}>{v}</span>
      {:else}
        <span class="chip" title={o?.hint}>{o?.label ?? v}</span>
      {/if}
    {:else}
      <span class="none">
        {emptyText}
        {#if quick && !disabled}
          · <button type="button" class="link" onclick={() => onchange([...selected, quick.value])}>
            {quick.label}
          </button>
        {/if}
      </span>
    {/each}
  </div>
  {#if open}
    <div class="pop" role="dialog" aria-label={title}>
      <input
        bind:this={filterInput}
        bind:value={filter}
        placeholder="Filter"
        spellcheck="false"
        onkeydown={onKey}
      />
      <div class="opts">
        {#each shown as o (o.value)}
          <button type="button" class="opt" onclick={() => toggle(o.value)}>
            <span class="tick">{isOn(o.value) ? "✓" : ""}</span>
            {#if o.color !== undefined}
              <span class="dot" style:background={labelColors(o.color).bg}></span>
            {/if}
            <span class="ol">{o.label}</span>
            {#if o.hint}<span class="oh">{o.hint}</span>{/if}
          </button>
        {:else}
          <div class="none pad">Nothing found.</div>
        {/each}
      </div>
      {#if !single}
        <div class="foot">
          <button type="button" class="btn" onclick={() => (open = false)}>Cancel</button>
          <button type="button" class="btn primary" onclick={commit}>Apply</button>
        </div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .picker {
    position: relative;
    padding: 6px 0;
    border-bottom: 1px solid var(--border-subtle);
  }
  .head {
    display: flex;
    width: 100%;
    justify-content: space-between;
    border: none;
    background: transparent;
    color: var(--text-secondary);
    font: inherit;
    font-weight: 600;
    padding: 0 0 4px;
    cursor: var(--cursor-action);
  }
  .head:hover:not(:disabled) {
    color: var(--accent);
  }
  .head:disabled {
    cursor: default;
  }
  .head:disabled .gear {
    display: none;
  }
  .values {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
  }
  .chip {
    padding: 1px 6px;
    border-radius: 9px;
    background: var(--bg-active);
    color: var(--text-primary);
  }
  .label {
    padding: 1px 7px;
    border-radius: 9px;
    font-weight: 600;
    font-size: 11px;
  }
  .none {
    color: var(--text-muted);
  }
  .pad {
    padding: 6px 8px;
  }
  .link {
    border: none;
    background: none;
    color: var(--accent);
    padding: 0;
    font: inherit;
    cursor: var(--cursor-action);
  }
  .pop {
    position: absolute;
    z-index: 30;
    top: 22px;
    right: 0;
    width: 240px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-subtle);
    border-radius: 6px;
    box-shadow: 0 6px 20px rgba(0, 0, 0, 0.35);
    display: flex;
    flex-direction: column;
  }
  .pop input {
    margin: 6px;
    padding: 4px 6px;
    background: var(--bg-editor);
    color: var(--text-primary);
    border: 1px solid var(--border-subtle);
    border-radius: 4px;
    font: inherit;
  }
  .opts {
    max-height: 220px;
    overflow: auto;
  }
  .opt {
    display: flex;
    align-items: center;
    gap: 6px;
    width: 100%;
    border: none;
    background: transparent;
    color: var(--text-primary);
    font: inherit;
    padding: 4px 8px;
    text-align: left;
    cursor: var(--cursor-action);
  }
  .opt:hover {
    background: var(--bg-hover);
  }
  .tick {
    width: 12px;
    color: var(--accent);
  }
  .dot {
    width: 10px;
    height: 10px;
    border-radius: 50%;
    flex: none;
  }
  .ol {
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .oh {
    margin-left: auto;
    color: var(--text-muted);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    max-width: 50%;
  }
  .foot {
    display: flex;
    justify-content: flex-end;
    gap: 6px;
    padding: 6px;
    border-top: 1px solid var(--border-subtle);
  }
  .btn {
    border: 1px solid var(--border-strong);
    background: var(--bg-surface);
    color: var(--text-primary);
    font: inherit;
    padding: 3px 10px;
    border-radius: 4px;
    cursor: var(--cursor-action);
  }
  .btn.primary {
    background: var(--accent);
    border-color: var(--accent);
    color: #fff;
  }
</style>
