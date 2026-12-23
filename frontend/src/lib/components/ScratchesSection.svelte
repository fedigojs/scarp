<script lang="ts">
  // Scratches under the Project tree: this project's subfolder, then everything else in the
  // scratch folder. Rows are dragged between folders and between the two parts.
  import Icon from "../icons/Icon.svelte";
  import { ide } from "../state/ide.svelte";
  import { keys } from "../ui/keys";
  import { reorderMoveAction } from "../actions/reorderGesture";
  import { canDrop, isUnder, scratchExtFor, type DropTarget } from "../state/scratchPaths";
  import type { FileEntry } from "../../../bindings/scarp/internal/workspace/models";
  import ContextMenu, { type ContextMenuItem } from "./ContextMenu.svelte";
  import ScratchFolderField from "./ScratchFolderField.svelte";
  import ScratchNode from "./ScratchNode.svelte";

  let sc = $derived(ide.scratches);
  let info = $derived(sc.info);
  let ready = $derived(info?.status === "ready");

  let menu = $state<{ x: number; y: number; items: ContextMenuItem[] } | null>(null);
  let renaming = $state<string | null>(null);
  /** The folder a new folder is being named in, and which part shows the field. */
  let naming = $state<{ dir: string; part: "project" | "shared" } | null>(null);
  let drag = $state<{ path: string; name: string; x: number; y: number } | null>(null);
  let dropOn = $state<DropTarget | null>(null);

  function showMenu(e: MouseEvent, items: ContextMenuItem[]) {
    e.preventDefault();
    e.stopPropagation();
    menu = { x: e.clientX, y: e.clientY, items };
  }

  function nameFolder(dir: string, part: "project" | "shared") {
    if (part === "project") sc.projectOpen = true;
    else sc.sharedOpen = true;
    naming = { dir, part };
  }

  function submitFolder(value: string | null) {
    const at = naming;
    naming = null;
    if (at && value?.trim()) void sc.createFolder(at.dir, value);
  }

  function submitRename(entry: FileEntry, value: string | null) {
    if (renaming !== entry.path) return; // Enter was followed by the field losing focus
    renaming = null;
    const next = value?.trim();
    if (next && next !== entry.name) void sc.rename(entry.path, next);
  }

  function rowMenu(e: MouseEvent, entry: FileEntry) {
    if (!info) return;
    sc.selected = entry.path;
    const inProject = isUnder(info.projectPath, entry.path);
    const dir = sc.dirOf(entry);
    const items: ContextMenuItem[] = [
      {
        label: "New Scratch File...",
        action: () => sc.newFile({ dir, ext: entry.isDir ? ".txt" : scratchExtFor(entry.name) }),
      },
      {
        label: "New Folder...",
        action: () => nameFolder(dir, inProject ? "project" : "shared"),
      },
      { divider: true },
    ];
    if (!entry.isDir) {
      const shown = `${info.display}/${entry.relPath}`;
      items.push({
        label: "Local History (Show & Revert)...",
        action: () => void ide.openFileHistory(shown, "local"),
      });
    }
    if (info.projectFolder) {
      items.push(
        inProject
          ? { label: "Move to Shared", action: () => void sc.move(entry.path, "shared") }
          : { label: "Move to This Project", action: () => void sc.move(entry.path, "project") },
      );
    }
    items.push(
      { label: "Rename...", action: () => (renaming = entry.path) },
      { divider: true },
      { label: "Move to Trash", danger: true, action: () => void sc.trash(entry) },
    );
    showMenu(e, items);
  }

  function partMenu(e: MouseEvent, part: "project" | "shared") {
    if (!info) return;
    const shared = part === "shared";
    const dir = shared ? info.root : info.projectPath;
    showMenu(e, [
      { label: "New Scratch File...", action: () => sc.newFile({ shared }) },
      { label: "New Folder...", disabled: !dir, action: () => nameFolder(dir, part) },
      ...(shared
        ? []
        : [
            { divider: true },
            { label: "Choose Another Folder...", action: () => (sc.binding = true) },
          ]),
    ]);
  }

  /** The folder or part under the pointer, when the dragged scratch can go there. */
  function targetAt(x: number, y: number, path: string): DropTarget | null {
    const el = document
      .elementFromPoint(x, y)
      ?.closest<HTMLElement>("[data-scratch-drop], [data-scratch-part]");
    const t = el?.dataset.scratchDrop ?? el?.dataset.scratchPart;
    return t && info && canDrop(path, t, info.root, info.projectPath) ? t : null;
  }

  function onPointerDown(e: PointerEvent) {
    const from = e.target as HTMLElement;
    const row = from.closest<HTMLElement>("[data-scratch]");
    const path = row?.dataset.scratch;
    if (e.button !== 0 || !path || from.closest("input, button")) return;
    const press = { x: e.clientX, y: e.clientY };

    const move = (ev: PointerEvent) => {
      const act = reorderMoveAction(press, ev);
      if (act === "cancel") return end(false);
      if (act === "wait" && !drag) return;
      drag = { path, name: path.split("/").pop() ?? path, x: ev.clientX, y: ev.clientY };
      dropOn = targetAt(ev.clientX, ev.clientY, path);
    };
    const up = () => end(true);
    const cancel = () => end(false);
    const key = (ev: KeyboardEvent) => {
      if (ev.key !== "Escape" || !drag) return;
      ev.preventDefault();
      ev.stopPropagation();
      end(false);
    };
    const swallow = (ev: MouseEvent) => {
      ev.stopPropagation();
      ev.preventDefault();
    };
    const end = (drop: boolean) => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
      window.removeEventListener("pointercancel", cancel);
      window.removeEventListener("keydown", key, { capture: true });
      const target = dropOn;
      const dragged = !!drag;
      drag = null;
      dropOn = null;
      document.body.style.userSelect = "";
      if (!dragged) return;
      // The release is no click on the row.
      window.addEventListener("click", swallow, { capture: true, once: true });
      setTimeout(() => window.removeEventListener("click", swallow, { capture: true }), 0);
      if (drop && target) void sc.move(path, target);
    };
    document.body.style.userSelect = "none";
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
    window.addEventListener("pointercancel", cancel);
    window.addEventListener("keydown", key, { capture: true });
  }

  const focus = (el: HTMLInputElement) => el.focus();
</script>

{#snippet chevron(open: boolean)}
  <span class="chevron" class:open>
    <svg
      viewBox="0 0 12 12"
      width="10"
      height="10"
      fill="none"
      stroke="currentColor"
      stroke-width="1.5"
    >
      <path d="M4.25 2.5 7.75 6l-3.5 3.5" stroke-linecap="round" stroke-linejoin="round" />
    </svg>
  </span>
{/snippet}

{#snippet part(id: "project" | "shared", label: string, hint: string, entries: FileEntry[])}
  {@const open = id === "project" ? sc.projectOpen : sc.sharedOpen}
  <div data-scratch-part={id}>
    <button
      type="button"
      class="part"
      class:drop={dropOn === id}
      title={hint}
      aria-expanded={open}
      onclick={() => {
        if (id === "project") sc.projectOpen = !open;
        else sc.sharedOpen = !open;
      }}
      oncontextmenu={(e) => partMenu(e, id)}
    >
      {@render chevron(open)}
      <span>{label}</span>
      {#if id === "project"}<span class="part-dir">{info?.projectFolder}</span>{/if}
    </button>
    {#if open}
      {#if naming?.part === id}
        <div class="naming">
          <input
            use:focus
            class="inline-input"
            placeholder="Folder name..."
            onblur={(e) => submitFolder(e.currentTarget.value)}
            onkeydown={(e) => {
              if (e.key === "Enter") submitFolder(e.currentTarget.value);
              if (e.key === "Escape") submitFolder(null);
            }}
          />
        </div>
      {/if}
      {#each entries as entry (entry.path)}
        <ScratchNode
          {entry}
          depth={1}
          {renaming}
          {dropOn}
          onmenu={rowMenu}
          onrename={submitRename}
        />
      {:else}
        <p class="empty">No scratches yet</p>
      {/each}
    {/if}
  </div>
{/snippet}

<section class="scratches" class:closed={!sc.sectionOpen}>
  <div class="head">
    <button
      type="button"
      class="head-title"
      title={info?.folder}
      aria-expanded={sc.sectionOpen}
      onclick={() => (sc.sectionOpen = !sc.sectionOpen)}
    >
      {@render chevron(sc.sectionOpen)}
      Scratches
    </button>
    {#if ready}
      <button
        type="button"
        class="tool-btn"
        title={keys("New Scratch File (⇧⌘N)")}
        onclick={() => sc.newFile()}
      >
        <Icon name="new-file" size={14} />
      </button>
      <button
        type="button"
        class="tool-btn"
        title="Refresh Scratches"
        onclick={() => void sc.load()}
      >
        <Icon name="refresh" size={14} />
      </button>
    {/if}
  </div>

  {#if sc.sectionOpen && info}
    {#if ready}
      <!-- svelte-ignore a11y_no_static_element_interactions -->
      <div class="body" onpointerdown={onPointerDown}>
        {#if info.projectFolder}
          {@render part(
            "project",
            "This Project",
            info.projectPath
              ? `${info.display}/${info.projectFolder}`
              : `${info.display}/${info.projectFolder} is created with the first scratch`,
            sc.projectEntries,
          )}
        {/if}
        {@render part("shared", "Shared", info.display, sc.sharedEntries)}
      </div>
    {:else}
      <div class="setup">
        {#if info.status === "unset"}
          <p>
            Choose a folder for scratches. It stays an ordinary folder that other programs can use
            too.
          </p>
        {/if}
        <ScratchFolderField inputClass="scratch-path" />
      </div>
    {/if}
  {/if}
</section>

{#if drag}
  <div class="ghost" style:left={`${drag.x + 12}px`} style:top={`${drag.y + 8}px`}>{drag.name}</div>
{/if}

{#if menu}
  <ContextMenu x={menu.x} y={menu.y} items={menu.items} onClose={() => (menu = null)} />
{/if}

<style>
  .scratches {
    flex: 0 1 auto;
    min-height: 120px;
    max-height: 45%;
    display: flex;
    flex-direction: column;
    border-top: 1px solid var(--border-subtle);
  }
  .scratches.closed {
    min-height: 0;
    flex-shrink: 0;
  }
  .head {
    height: 28px;
    flex-shrink: 0;
    display: flex;
    align-items: center;
    gap: 2px;
    padding: 0 6px 0 4px;
  }
  .head-title {
    flex: 1;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: 5px;
    height: 100%;
    padding: 0 4px;
    font-size: 11px;
    font-weight: 600;
    letter-spacing: 0.05em;
    text-transform: uppercase;
    text-align: left;
    color: var(--text-secondary);
  }
  .tool-btn {
    width: 21px;
    height: 21px;
    border-radius: 2px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: var(--text-muted);
  }
  .tool-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }
  .body {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding-bottom: 8px;
  }
  .part {
    width: 100%;
    height: 24px;
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 0 8px;
    font-size: 12px;
    font-weight: 600;
    text-align: left;
    color: var(--text-secondary);
  }
  .part:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }
  .part.drop {
    background: color-mix(in srgb, var(--accent) 22%, transparent);
    box-shadow: inset 0 0 0 1px var(--accent);
  }
  .part-dir {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-weight: 400;
    font-size: 11px;
    color: var(--text-muted);
  }
  .chevron {
    width: 11px;
    height: 11px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: var(--text-muted);
    transition: transform 0.1s;
    flex-shrink: 0;
  }
  .chevron.open {
    transform: rotate(90deg);
  }
  .empty {
    margin: 0;
    padding: 3px 8px 5px 38px;
    font-size: 11.5px;
    color: var(--text-muted);
  }
  .naming {
    padding: 2px 8px 4px 38px;
  }
  .inline-input {
    width: 100%;
    height: 20px;
    padding: 0 5px;
    border-radius: 2px;
    border: 1px solid var(--accent);
    background: var(--bg-editor);
    color: var(--text-primary);
    font-size: 12px;
    outline: none;
  }
  .setup {
    padding: 2px 12px 12px;
    overflow-y: auto;
    font-size: 12px;
    color: var(--text-muted);
  }
  .setup p {
    margin: 0 0 8px;
    line-height: 1.45;
  }
  .setup :global(.scratch-path) {
    width: 100%;
    min-width: 0;
    height: 24px;
    padding: 0 6px;
    border-radius: var(--radius-sm);
    border: 1px solid var(--border-strong);
    background: var(--bg-editor);
    color: var(--text-primary);
    font-size: 12px;
  }
  .ghost {
    position: fixed;
    z-index: 1000;
    padding: 2px 8px;
    border-radius: var(--radius-sm);
    border: 1px solid var(--border-strong);
    background: var(--bg-elevated);
    color: var(--text-primary);
    font-size: 12px;
    pointer-events: none;
  }
</style>
