<script lang="ts">
  import { onDestroy, onMount, tick } from "svelte";
  import { ide } from "../state/ide.svelte";
  import * as LogService from "../../../bindings/scarp/internal/applog/service";
  import {
    applyParsed,
    createLogParser,
    matchesFilters,
    type CategoryFilter,
    type LevelFilter,
    type LogEntry,
    type LogFileName,
  } from "../diag/logView";

  const FILES: LogFileName[] = ["scarp.log", "git.log", "crash.log"];
  const SHOWN_MAX = 1000;
  const POLL_MS = 2000;

  let file = $state<LogFileName>("scarp.log");
  let level = $state<LevelFilter>("all");
  let category = $state<CategoryFilter>("all");
  let query = $state("");
  let entries = $state<LogEntry[]>([]);
  let missing = $state(false);
  let error = $state("");
  let expanded = $state<Record<number, boolean>>({});
  let listEl = $state<HTMLDivElement | null>(null);

  let parser = createLogParser("scarp.log");
  let openId: number | null = null;
  let ident = "";
  let offset = -1;
  let timer: ReturnType<typeof setTimeout> | null = null;
  let loading = false;
  let generation = 0;

  const filtered = $derived(entries.filter((e) => matchesFilters(e, level, category, query)));
  const shown = $derived(filtered.length > SHOWN_MAX ? filtered.slice(-SHOWN_MAX) : filtered);

  function atBottom(): boolean {
    if (!listEl) return true;
    return listEl.scrollHeight - listEl.scrollTop - listEl.clientHeight < 24;
  }

  async function load() {
    if (loading) return;
    loading = true;
    const gen = generation;
    try {
      const chunk = await LogService.ReadLog(file, ident, offset);
      if (gen !== generation) return; // the file was switched meanwhile
      error = "";
      missing = chunk.missing;
      const stick = atBottom();
      if (chunk.reset) {
        openId = null;
        parser = createLogParser(file);
        entries = [];
        expanded = {};
      }
      ident = chunk.ident;
      offset = chunk.offset;
      if (chunk.text || chunk.reset) {
        const merged = applyParsed(entries, openId, parser.push(chunk.text), parser.open);
        entries = merged.entries;
        openId = merged.openId;
        if (stick || chunk.reset) {
          await tick();
          if (listEl) listEl.scrollTop = listEl.scrollHeight;
        }
      }
    } catch (err) {
      error = String(err);
    } finally {
      loading = false;
    }
  }

  function schedule() {
    timer = setTimeout(async () => {
      await load();
      if (timer !== null) schedule();
    }, POLL_MS);
  }

  function selectFile(f: LogFileName) {
    if (f === file) return;
    generation++;
    file = f;
    ident = "";
    offset = -1;
    entries = [];
    expanded = {};
    openId = null;
    parser = createLogParser(f);
    void load();
  }

  async function clearLogs() {
    if (await ide.clearLogs()) {
      generation++;
      ident = "";
      offset = -1;
      void load();
    }
  }

  function toggle(id: number) {
    expanded = { ...expanded, [id]: !expanded[id] };
  }

  onMount(() => {
    void load();
    schedule();
  });

  onDestroy(() => {
    if (timer) clearTimeout(timer);
    timer = null;
  });
</script>

<div class="logs">
  <div class="bar">
    <div class="seg">
      {#each FILES as f (f)}
        <button type="button" class:on={file === f} onclick={() => selectFile(f)}>{f}</button>
      {/each}
    </div>
    <div class="seg">
      <button type="button" class:on={level === "all"} onclick={() => (level = "all")}>All</button>
      <button type="button" class:on={level === "warn"} onclick={() => (level = "warn")}>
        Warnings
      </button>
      <button type="button" class:on={level === "error"} onclick={() => (level = "error")}>
        Errors
      </button>
    </div>
    <div class="seg">
      <button
        type="button"
        class:on={category === "freezes"}
        title="UI freezes, slow clicks, a busy main thread, slow git commands"
        onclick={() => (category = category === "freezes" ? "all" : "freezes")}
      >
        Freezes
      </button>
      <button
        type="button"
        class:on={category === "processes"}
        title="Language servers, terminals, run configurations, startup, crashes"
        onclick={() => (category = category === "processes" ? "all" : "processes")}
      >
        Processes
      </button>
    </div>
    <input class="search" type="search" placeholder="Search" bind:value={query} />
    <span class="count">
      {filtered.length === entries.length
        ? `${entries.length} entries`
        : `${filtered.length} of ${entries.length}`}
    </span>
    <span class="spacer"></span>
    <button type="button" class="act" onclick={() => void ide.revealLogFile()}>Reveal</button>
    <button type="button" class="act" onclick={() => void ide.exportLogs()}>Export Logs...</button>
    <button type="button" class="act danger" onclick={() => void clearLogs()}>Clear Logs...</button>
  </div>

  <div class="list" bind:this={listEl}>
    {#if !ide.settings.diagnosticLogging}
      <div class="note">
        Diagnostic logging is off. Turn it on in Settings → Files &amp; General → Diagnostics.
      </div>
    {/if}
    {#if error}
      <div class="note err">Cannot read {file}: {error}</div>
    {:else if missing}
      <div class="empty">
        {file === "crash.log" ? "No crashes recorded." : `Nothing in ${file} yet.`}
      </div>
    {:else if entries.length > 0 && filtered.length === 0}
      <div class="empty">No entries match the filters.</div>
    {/if}
    {#if filtered.length > shown.length}
      <div class="note">Showing the newest {SHOWN_MAX} of {filtered.length} matching entries.</div>
    {/if}
    {#each shown as e (e.id)}
      <div class="row lvl-{e.level}">
        <button
          type="button"
          class="line"
          class:has-details={!!e.details}
          onclick={() => e.details && toggle(e.id)}
        >
          <span class="chev">{e.details ? (expanded[e.id] ? "▾" : "▸") : ""}</span>
          {#if e.time}<span class="time">{e.time.slice(11)}</span>{/if}
          <span class="lvl">{e.level === "info" ? "" : e.level}</span>
          {#if e.component}<span class="comp">{e.component}</span>{/if}
          <span class="msg">{e.message}</span>
        </button>
        {#if e.details && expanded[e.id]}
          <pre class="details">{e.details}</pre>
        {/if}
      </div>
    {/each}
  </div>
</div>

<style>
  .logs {
    height: 100%;
    display: flex;
    flex-direction: column;
    background: var(--bg-editor);
    min-height: 0;
  }
  .bar {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 4px 10px;
    border-bottom: 1px solid var(--border-subtle);
    background: var(--bg-surface);
    font-size: 11px;
    color: var(--text-muted);
    flex-shrink: 0;
    flex-wrap: wrap;
  }
  .seg {
    display: inline-flex;
    border: 1px solid var(--border-subtle);
    border-radius: 3px;
    overflow: hidden;
  }
  .seg button {
    height: 20px;
    padding: 0 8px;
    font-size: 10.5px;
    color: var(--text-muted);
    background: var(--bg-editor);
  }
  .seg button + button {
    border-left: 1px solid var(--border-subtle);
  }
  .seg button.on {
    color: var(--text-primary);
    background: var(--accent-soft);
  }
  .search {
    height: 20px;
    width: 180px;
    padding: 0 6px;
    font-size: 11px;
    border: 1px solid var(--border-subtle);
    border-radius: 3px;
    background: var(--bg-editor);
    color: var(--text-primary);
  }
  .spacer {
    flex: 1;
  }
  .act {
    height: 20px;
    padding: 0 8px;
    font-size: 10.5px;
    color: var(--text-muted);
    border: 1px solid var(--border-subtle);
    border-radius: 3px;
    background: var(--bg-editor);
  }
  .act:hover {
    color: var(--text-primary);
  }
  .act.danger:hover {
    color: var(--red);
  }
  .list {
    flex: 1;
    overflow: auto;
    padding: 4px 0;
    font-family: var(--font-mono);
    font-size: 11.5px;
    min-height: 0;
  }
  .row .line {
    display: flex;
    gap: 8px;
    width: 100%;
    text-align: left;
    padding: 1px 10px;
    align-items: baseline;
    color: var(--text-secondary, var(--text-primary));
    cursor: default;
    user-select: text;
  }
  .row .line.has-details {
    cursor: var(--cursor-action);
  }
  .row .line:hover {
    background: var(--bg-hover, rgba(127, 127, 127, 0.08));
  }
  .chev {
    width: 10px;
    flex-shrink: 0;
    color: var(--text-muted);
  }
  .time {
    color: var(--text-muted);
    flex-shrink: 0;
  }
  .lvl {
    width: 40px;
    flex-shrink: 0;
    text-transform: uppercase;
    font-size: 10px;
  }
  .lvl-warn .lvl {
    color: var(--yellow);
  }
  .lvl-error .lvl,
  .lvl-error .msg {
    color: var(--red);
  }
  .comp {
    color: var(--purple);
    flex-shrink: 0;
    min-width: 40px;
  }
  .msg {
    white-space: pre-wrap;
    word-break: break-word;
  }
  .details {
    margin: 0 10px 4px 28px;
    padding: 6px 8px;
    background: var(--bg-surface);
    border-left: 2px solid var(--border-subtle);
    white-space: pre-wrap;
    word-break: break-word;
    font-size: 11px;
    color: var(--text-muted);
    user-select: text;
  }
  .empty,
  .note {
    padding: 8px 12px;
    color: var(--text-muted);
    font-family: var(--font-ui, inherit);
  }
  .note.err {
    color: var(--red);
  }
</style>
