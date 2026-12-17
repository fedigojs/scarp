<script lang="ts">
  import { keys } from "../ui/keys";
  import { tick } from "svelte";
  import { ide } from "../state/ide.svelte";
  import { ci } from "../ci/ci.svelte";
  import { isErrorLine, logClock, logPieces, stripAnsi, type LogPiece } from "../ci/ciView";
  import * as CIService from "../../../bindings/scarp/internal/ci/service";
  import * as PathPickService from "../../../bindings/scarp/internal/pathpick/service";
  import type { LogLine } from "../../../bindings/scarp/internal/ci/models";

  const PREFS_KEY = "scarp.ci.log";

  function loadPrefs(): { wrap: boolean; time: boolean } {
    try {
      return { wrap: true, time: false, ...JSON.parse(localStorage.getItem(PREFS_KEY) ?? "{}") };
    } catch {
      return { wrap: true, time: false };
    }
  }

  const prefs = loadPrefs();
  let wrap = $state(prefs.wrap);
  let showTime = $state(prefs.time);
  let query = $state("");
  let current = $state(0);
  let logEl = $state<HTMLDivElement | null>(null);
  let searchEl = $state<HTMLInputElement | null>(null);
  let stickToEnd = $state(true);
  let copied = $state(false);

  $effect(() => {
    try {
      localStorage.setItem(PREFS_KEY, JSON.stringify({ wrap, time: showTime }));
    } catch {
      // not remembered
    }
  });

  let root = $derived(ide.activeProject?.info.root ?? "");
  let repoName = $derived(
    (ci.project?.fullName ?? "").split("/").pop() || root.split("/").pop() || "",
  );

  // Text of each line without terminal colours, computed once per line.
  const plain = new WeakMap<LogLine, string>();
  function text(l: LogLine): string {
    let t = plain.get(l);
    if (t === undefined) {
      t = stripAnsi(l.text);
      plain.set(l, t);
    }
    return t;
  }
  const piecesCache = new WeakMap<LogLine, LogPiece[]>();
  function pieces(l: LogLine): LogPiece[] {
    let p = piecesCache.get(l);
    if (!p) {
      p = logPieces(text(l), repoName);
      piecesCache.set(l, p);
    }
    return p;
  }

  let matches = $derived.by(() => {
    const q = query.trim().toLowerCase();
    if (!q) return [] as number[];
    const out: number[] = [];
    ci.log.forEach((l, i) => {
      if (text(l).toLowerCase().includes(q)) out.push(i);
    });
    return out;
  });
  let matchSet = $derived(new Set(matches));
  let firstError = $derived(ci.log.findIndex((l) => l.type === 0 && isErrorLine(text(l))));

  $effect(() => {
    void query;
    current = 0;
  });

  // Follow the end of a streaming log unless the user scrolled up to read.
  $effect(() => {
    void ci.log.length;
    if (!logEl || !stickToEnd || query) return;
    void tick().then(() => {
      if (logEl) logEl.scrollTop = logEl.scrollHeight;
    });
  });

  // A new step starts at its end again.
  $effect(() => {
    void ci.step?.id;
    stickToEnd = true;
  });

  function onScroll() {
    if (!logEl) return;
    stickToEnd = logEl.scrollHeight - logEl.scrollTop - logEl.clientHeight < 30;
  }

  async function reveal(index: number) {
    await tick();
    const row = logEl?.querySelector<HTMLElement>(`[data-i="${index}"]`);
    if (!row || !logEl) return;
    stickToEnd = false;
    row.scrollIntoView({ block: "center" });
  }

  function step(delta: number) {
    if (!matches.length) return;
    current = (current + delta + matches.length) % matches.length;
    void reveal(matches[current]);
  }

  function onSearchKey(e: KeyboardEvent) {
    if (e.key === "Enter") {
      e.preventDefault();
      step(e.shiftKey ? -1 : 1);
    } else if (e.key === "Escape") {
      query = "";
      logEl?.focus();
    }
  }

  function onLogKey(e: KeyboardEvent) {
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "f") {
      e.preventDefault();
      e.stopPropagation();
      searchEl?.focus();
      searchEl?.select();
    }
  }

  function allText(): string {
    return ci.log.map((l) => text(l)).join("\n") + "\n";
  }

  async function copyAll() {
    try {
      await navigator.clipboard.writeText(allText());
      copied = true;
      setTimeout(() => (copied = false), 1500);
    } catch (err) {
      ide.notify(`Copy failed: ${ide.cleanErr(err)}`);
    }
  }

  async function save() {
    const name = `${ci.open?.seq || ci.open?.number || "pipeline"}-${ci.step?.name ?? "step"}`
      .replace(/[^\w.-]+/g, "-")
      .replace(/^-+|-+$/g, "");
    try {
      const dest = await PathPickService.PickSave({
        title: "Save Step Log",
        fileName: `${name}.log`,
        startDir: "~/Downloads",
      });
      if (!dest) return;
      await CIService.SaveLog(dest, allText());
      ide.notify(`Saved the log to ${dest}`);
    } catch (err) {
      ide.notify(`Save log failed: ${ide.cleanErr(err)}`);
    }
  }

  function openRef(p: LogPiece) {
    if (!p.path || !root) return;
    // A drag that selected text across the path is a copy, not a click on it.
    if (!(window.getSelection()?.isCollapsed ?? true)) return;
    void ide.openFileAt(`${root.replace(/\/+$/, "")}/${p.path}`, p.line ?? 1, p.col ?? 1);
  }
</script>

<div class="log-col">
  {#if ci.step}
    <div class="tools">
      <input
        class="find"
        type="search"
        placeholder={keys("Find in log (⌘F)")}
        bind:this={searchEl}
        bind:value={query}
        onkeydown={onSearchKey}
        spellcheck="false"
      />
      {#if query}
        <span class="muted">{matches.length ? `${current + 1}/${matches.length}` : "0"}</span>
        <button type="button" class="tb" title={keys("Previous (⇧Enter)")} onclick={() => step(-1)}>
          ↑
        </button>
        <button type="button" class="tb" title="Next (Enter)" onclick={() => step(1)}>↓</button>
      {/if}
      <span class="spacer"></span>
      {#if firstError >= 0}
        <button
          type="button"
          class="tb err-btn"
          title="Scroll to the first line that reports an error"
          onclick={() => void reveal(firstError)}
        >
          First Error
        </button>
      {/if}
      <label class="tg" title="Wrap long lines">
        <input type="checkbox" bind:checked={wrap} /> Wrap
      </label>
      <label class="tg" title="Time since the step started">
        <input type="checkbox" bind:checked={showTime} /> Time
      </label>
      <button
        type="button"
        class="tb"
        title="Copy the whole log"
        disabled={!ci.log.length}
        onclick={() => void copyAll()}
      >
        {copied ? "Copied" : "Copy"}
      </button>
      <button
        type="button"
        class="tb"
        title="Save the log to a file"
        disabled={!ci.log.length}
        onclick={() => void save()}
      >
        Save…
      </button>
    </div>
  {/if}
  <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
  <div
    class="log"
    class:nowrap={!wrap}
    bind:this={logEl}
    onscroll={onScroll}
    onkeydown={onLogKey}
    tabindex="0"
    role="log"
  >
    {#if !ci.step}
      <div class="empty">Choose a step to see its log.</div>
    {:else}
      {#if ci.logError}<div class="note">{ci.logError}</div>{/if}
      {#if ci.logLoading}<div class="empty">Loading…</div>{/if}
      {#if ci.logPlan === "wait"}
        <div class="empty">
          GitHub shares a job's log only after the whole job has finished. It will load here by
          itself.
        </div>
      {:else if !ci.logLoading && !ci.log.length && !ci.logError}
        <div class="empty">
          {ci.step.state === "pending" || ci.step.state === "blocked"
            ? "The step has not started."
            : ci.following
              ? "Waiting for output…"
              : "No output."}
        </div>
      {/if}
      {#each ci.log as l, i (i)}
        <div
          class="ln"
          class:meta={l.type !== 0}
          class:hit={matchSet.has(i)}
          class:cur={matches[current] === i}
          class:first-err={i === firstError}
          data-i={i}
        >
          <span class="no">{l.line + 1}</span>
          {#if showTime}<span class="tm">{logClock(l.time)}</span>{/if}
          <span class="tx">
            {#each pieces(l) as p, k (k)}{#if p.path}<button
                  type="button"
                  class="ref"
                  title="Open {p.path}:{p.line}"
                  onclick={() => openRef(p)}
                >
                  {p.text}
                </button>{:else}{p.text}{/if}{/each}
          </span>
        </div>
      {/each}
      {#if ci.following}<div class="live">● live</div>{/if}
    {/if}
  </div>
</div>

<style>
  .log-col {
    display: flex;
    flex-direction: column;
    min-height: 0;
    min-width: 0;
  }
  .tools {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 4px 8px;
    border-bottom: 1px solid var(--border-subtle);
    font-size: 11px;
  }
  .find {
    width: 190px;
    padding: 2px 6px;
    border-radius: 4px;
    border: 1px solid var(--border-subtle);
    background: var(--bg-editor);
    color: var(--text-primary);
    font: inherit;
  }
  .spacer {
    flex: 1;
  }
  .muted {
    color: var(--text-muted);
  }
  .tb {
    padding: 1px 7px;
    border-radius: 4px;
    border: 1px solid var(--border-subtle);
    background: transparent;
    color: var(--text-secondary);
    font: inherit;
    cursor: var(--cursor-action);
  }
  .tb:hover:not(:disabled) {
    color: var(--text-primary);
    background: var(--bg-hover);
  }
  .tb:disabled {
    opacity: 0.5;
    cursor: default;
  }
  .err-btn {
    color: var(--red);
    border-color: color-mix(in srgb, var(--red) 50%, transparent);
  }
  .tg {
    display: inline-flex;
    align-items: center;
    gap: 3px;
    color: var(--text-secondary);
    cursor: var(--cursor-action);
    -webkit-user-select: none;
    user-select: none;
  }
  .log {
    flex: 1;
    min-height: 0;
    overflow: auto;
    font-family: var(--font-mono);
    font-size: 12px;
    line-height: 1.45;
    padding: 4px 0;
    outline: none;
    /* The app turns selection off everywhere; a log is read and copied. */
    -webkit-user-select: text;
    user-select: text;
    cursor: text;
  }
  .empty,
  .note {
    padding: 10px;
    color: var(--text-muted);
    font-family: var(--font-ui);
  }
  .note {
    color: var(--text-secondary);
  }
  .ln {
    display: flex;
    white-space: pre-wrap;
    word-break: break-all;
  }
  .nowrap .ln {
    white-space: pre;
    word-break: normal;
    width: max-content;
    min-width: 100%;
  }
  .ln.meta {
    color: var(--text-muted);
  }
  .ln.hit {
    background: color-mix(in srgb, #e5c07b 14%, transparent);
  }
  .ln.cur {
    background: color-mix(in srgb, #e5c07b 32%, transparent);
  }
  .ln.first-err .no {
    color: var(--red);
  }
  .no {
    flex-shrink: 0;
    width: 48px;
    padding-right: 10px;
    text-align: right;
    color: var(--text-muted);
    -webkit-user-select: none;
    user-select: none;
  }
  .tm {
    flex-shrink: 0;
    padding-right: 10px;
    color: var(--text-muted);
    -webkit-user-select: none;
    user-select: none;
  }
  .tx {
    flex: 1;
    min-width: 0;
  }
  .ref {
    display: inline;
    padding: 0;
    border: none;
    background: none;
    font: inherit;
    color: var(--accent-text);
    text-decoration: underline;
    text-decoration-color: color-mix(in srgb, var(--accent-text) 45%, transparent);
    cursor: var(--cursor-action);
    white-space: inherit;
    word-break: inherit;
    text-align: left;
    /* A button's text is not selectable by default: a selection would stop at each path. */
    -webkit-user-select: text;
    user-select: text;
  }
  .live {
    padding: 4px 10px;
    color: #e5c07b;
  }
</style>
