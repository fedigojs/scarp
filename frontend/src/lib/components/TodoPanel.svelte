<script lang="ts">
  import { ide } from "../state/ide.svelte";
  import FileIcon from "./FileIcon.svelte";
  import * as WorkspaceService from "../../../bindings/scarp/internal/workspace/service";
  import * as RemoteService from "../../../bindings/scarp/internal/remote/service";
  import type { SearchResponse } from "../../../bindings/scarp/internal/workspace/models";

  const TAGS = ["TODO", "FIXME", "HACK", "XXX", "BUG", "NOTE"] as const;
  type Tag = (typeof TAGS)[number];
  // Word-bounded, upper-case markers as used in comments: "TODO:", "FIXME(igor)", "// XXX".
  const QUERY = `\\b(${TAGS.join("|")})\\b`;
  const TAG_RE = new RegExp(QUERY);

  interface TodoItem {
    path: string;
    line: number;
    col: number;
    tag: Tag;
    text: string;
  }
  interface TodoFile {
    path: string;
    relPath: string;
    name: string;
    items: TodoItem[];
  }

  let files = $state<TodoFile[]>([]);
  let busy = $state(false);
  let error = $state("");
  let truncated = $state(false);
  let scannedRoot = $state("");
  let activeTags = $state<Set<Tag>>(new Set(["TODO", "FIXME", "HACK", "XXX", "BUG"]));
  let filter = $state("");
  let collapsed = $state<Set<string>>(new Set());

  const projectRoot = $derived(ide.activeProject?.info.root ?? "");

  // Scan once per project when the panel becomes visible; the user can rescan manually.
  $effect(() => {
    const root = projectRoot;
    if (root && root !== scannedRoot && !busy) void scan();
  });

  async function scan() {
    const project = ide.activeProject;
    if (!project) return;
    busy = true;
    error = "";
    scannedRoot = project.info.root;
    try {
      const resp: SearchResponse | null =
        project.remoteHost && project.remoteRoot
          ? await RemoteService.SearchRemoteInProject(
              project.remoteHost,
              project.remoteRoot,
              QUERY,
              true,
              true,
              "",
              1000,
            )
          : await WorkspaceService.SearchInWorkspace(
              project.info.root,
              QUERY,
              true,
              true,
              "",
              3000,
            );
      truncated = !!resp?.truncated;
      files = (resp?.files ?? []).map((f) => ({
        path: f.path,
        relPath: f.relPath,
        name: f.name,
        items: (f.matches ?? []).map((m) => {
          const tag = (m.lineText.slice(m.matchStart, m.matchEnd).match(TAG_RE)?.[1] ??
            "TODO") as Tag;
          return {
            path: f.path,
            line: m.line,
            col: m.col,
            tag,
            text: cleanText(m.lineText, m.matchStart),
          };
        }),
      }));
    } catch (err) {
      error = String(err);
      files = [];
    } finally {
      busy = false;
    }
  }

  // Show the comment from the marker onward, without comment leaders/closers.
  function cleanText(line: string, start: number): string {
    return line
      .slice(start)
      .replace(/\s*(\*\/|-->|#\})\s*$/, "")
      .trim();
  }

  const visible = $derived.by(() => {
    const q = filter.trim().toLowerCase();
    const out: TodoFile[] = [];
    for (const f of files) {
      const items = f.items.filter(
        (it) =>
          activeTags.has(it.tag) &&
          (!q || it.text.toLowerCase().includes(q) || f.relPath.toLowerCase().includes(q)),
      );
      if (items.length) out.push({ ...f, items });
    }
    return out;
  });

  const counts = $derived.by(() => {
    const c: Record<string, number> = {};
    for (const f of files) for (const it of f.items) c[it.tag] = (c[it.tag] ?? 0) + 1;
    return c;
  });

  const totalVisible = $derived(visible.reduce((n, f) => n + f.items.length, 0));

  function toggleTag(tag: Tag) {
    const next = new Set(activeTags);
    if (next.has(tag)) next.delete(tag);
    else next.add(tag);
    activeTags = next;
  }

  function toggleFile(path: string) {
    const next = new Set(collapsed);
    if (next.has(path)) next.delete(path);
    else next.add(path);
    collapsed = next;
  }
</script>

<div class="todo">
  <div class="bar">
    {#each TAGS as tag (tag)}
      <button
        type="button"
        class="chip tag-{tag.toLowerCase()}"
        class:on={activeTags.has(tag)}
        onclick={() => toggleTag(tag)}
        title="Show {tag} items"
      >
        {tag}
        <span class="cnt">{counts[tag] ?? 0}</span>
      </button>
    {/each}
    <input class="filter" placeholder="Filter…" bind:value={filter} spellcheck="false" />
    <span class="summary">
      {#if busy}Scanning…{:else}{totalVisible} items{truncated ? " (truncated)" : ""}{/if}
    </span>
    <button
      type="button"
      class="rescan"
      onclick={() => void scan()}
      disabled={busy}
      title="Rescan project"
    >
      ⟳
    </button>
  </div>

  <div class="list">
    {#if !projectRoot}
      <div class="empty">Open a project to see its TODOs.</div>
    {:else if error}
      <div class="empty err">{error}</div>
    {:else if !busy && visible.length === 0}
      <div class="empty">No matching TODO / FIXME comments.</div>
    {:else}
      {#each visible as f (f.path)}
        <button type="button" class="file" onclick={() => toggleFile(f.path)}>
          <span class="caret">{collapsed.has(f.path) ? "▸" : "▾"}</span>
          <FileIcon name={f.name} />
          <span class="fname">{f.name}</span>
          <span class="fpath">{f.relPath}</span>
          <span class="fcount">{f.items.length}</span>
        </button>
        {#if !collapsed.has(f.path)}
          {#each f.items as it (`${it.line}:${it.col}`)}
            <button
              type="button"
              class="item"
              onclick={() => void ide.openFileAt(it.path, it.line, it.col)}
            >
              <span class="badge tag-{it.tag.toLowerCase()}">{it.tag}</span>
              <span class="text">
                {it.text.replace(TAG_RE, "").replace(/^[\s:(\-]+/, "") || it.tag}
              </span>
              <span class="ln">:{it.line}</span>
            </button>
          {/each}
        {/if}
      {/each}
    {/if}
  </div>
</div>

<style>
  .todo {
    display: flex;
    flex-direction: column;
    height: 100%;
    font-family: var(--font-ui);
    font-size: 12px;
    color: var(--text-primary);
  }
  .bar {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 6px 10px;
    border-bottom: 1px solid var(--border-subtle);
    flex-wrap: wrap;
  }
  .chip {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    padding: 2px 8px;
    border-radius: 10px;
    border: 1px solid var(--border-subtle);
    background: transparent;
    color: var(--text-muted);
    font: inherit;
    font-size: 11px;
    cursor: pointer;
    opacity: 0.6;
  }
  .chip.on {
    opacity: 1;
    border-color: var(--border-strong);
    background: var(--bg-hover);
  }
  .cnt {
    color: var(--text-muted);
    font-family: var(--font-mono);
  }
  .filter {
    flex: 1;
    min-width: 120px;
    max-width: 280px;
    margin-left: 6px;
    padding: 3px 8px;
    border-radius: 4px;
    border: 1px solid var(--border-subtle);
    background: var(--bg-editor);
    color: var(--text-primary);
    font: inherit;
  }
  .summary {
    margin-left: auto;
    color: var(--text-muted);
  }
  .rescan {
    border: none;
    background: transparent;
    color: var(--text-secondary);
    cursor: pointer;
    font-size: 14px;
  }
  .list {
    flex: 1;
    overflow: auto;
    padding: 4px 0;
  }
  .file,
  .item {
    display: flex;
    align-items: center;
    gap: 6px;
    width: 100%;
    border: none;
    background: transparent;
    color: inherit;
    font: inherit;
    text-align: left;
    cursor: pointer;
    padding: 2px 10px;
  }
  .file:hover,
  .item:hover {
    background: var(--bg-hover);
  }
  .caret {
    width: 10px;
    color: var(--text-muted);
  }
  .fname {
    color: var(--text-bright);
  }
  .fpath {
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .fcount {
    margin-left: auto;
    color: var(--text-muted);
    font-family: var(--font-mono);
  }
  .item {
    padding-left: 34px;
  }
  .badge {
    flex: none;
    font-family: var(--font-mono);
    font-size: 10px;
    font-weight: 600;
    padding: 0 5px;
    border-radius: 3px;
    border: 1px solid currentColor;
  }
  .text {
    font-family: var(--font-mono);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .ln {
    margin-left: auto;
    color: var(--text-muted);
    font-family: var(--font-mono);
  }
  .tag-todo {
    color: #5ab0f6;
  }
  .tag-fixme,
  .tag-bug {
    color: #f2777a;
  }
  .tag-hack,
  .tag-xxx {
    color: #f0b45a;
  }
  .tag-note {
    color: #8fc98f;
  }
  .chip.on.tag-todo,
  .chip.on.tag-fixme,
  .chip.on.tag-bug,
  .chip.on.tag-hack,
  .chip.on.tag-xxx,
  .chip.on.tag-note {
    border-color: currentColor;
  }
  .empty {
    padding: 14px;
    color: var(--text-muted);
  }
  .empty.err {
    color: var(--red);
  }
</style>
