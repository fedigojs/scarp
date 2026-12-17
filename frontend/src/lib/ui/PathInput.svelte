<script lang="ts">
  // A text field for a local path with a folder button that opens the native picker.
  // Typing stays possible; the button only fills the field in.
  import * as PathPickService from "../../../bindings/scarp/internal/pathpick/service";

  interface Props {
    value: string;
    /** What may be chosen: a file, a folder, or either. */
    kind?: "file" | "dir" | "any";
    /** Title of the native dialog. */
    title?: string;
    /** Project root: choices inside it are stored relative to it. Empty = absolute paths. */
    root?: string;
    /** Folder to open when the field is empty ("~/.ssh", or relative to root). */
    startDir?: string;
    /** Store paths under the home folder as "~/…". */
    home?: boolean;
    /** Store the project root itself as "" instead of ".". */
    rootAsEmpty?: boolean;
    /** False hides the button, e.g. for remote projects the native picker can't see. */
    pickable?: boolean;
    id?: string;
    placeholder?: string;
    /** Classes for the input, so each place keeps its own field style. */
    class?: string;
    tooltip?: string;
    oninput?: (e: Event) => void;
    /** Called after a path was picked and written into the field. */
    onpick?: (path: string) => void;
    onerror?: (message: string) => void;
  }

  let {
    value = $bindable(""),
    kind = "file",
    title = "",
    root = "",
    startDir = "",
    home = false,
    rootAsEmpty = false,
    pickable = true,
    id,
    placeholder = "",
    class: inputClass = "",
    tooltip,
    oninput,
    onpick,
    onerror,
  }: Props = $props();

  let busy = $state(false);

  const defaultTitle = $derived(
    kind === "dir" ? "Choose Folder" : kind === "any" ? "Choose File or Folder" : "Choose File",
  );

  async function browse() {
    if (busy) return;
    busy = true;
    try {
      let p = await PathPickService.Pick({
        title: title || defaultTitle,
        kind,
        value,
        root,
        startDir,
        home,
      });
      if (!p) return;
      if (p === "." && rootAsEmpty) p = "";
      value = p;
      onpick?.(p);
    } catch (err) {
      const msg = String((err as { message?: string })?.message ?? err);
      if (onerror) onerror(msg);
      else console.error("PathPick:", msg);
    } finally {
      busy = false;
    }
  }
</script>

<div class="path-input" class:pickable>
  <input
    {id}
    class={inputClass}
    bind:value
    {placeholder}
    title={tooltip}
    spellcheck="false"
    autocomplete="off"
    {oninput}
  />
  {#if pickable}
    <button
      type="button"
      class="pi-browse"
      title={`${title || defaultTitle}…`}
      aria-label={title || defaultTitle}
      disabled={busy}
      onclick={() => void browse()}
    >
      <svg width="14" height="12" viewBox="0 0 14 12" aria-hidden="true">
        <path
          d="M1.5 2.5a1 1 0 0 1 1-1h3l1.4 1.5h4.6a1 1 0 0 1 1 1v6.5a1 1 0 0 1-1 1h-9a1 1 0 0 1-1-1z"
          fill="none"
          stroke="currentColor"
          stroke-width="1.2"
          stroke-linejoin="round"
        />
      </svg>
    </button>
  {/if}
</div>

<style>
  .path-input {
    position: relative;
    display: flex;
    align-items: center;
    min-width: 0;
  }

  .path-input > input {
    flex: 1;
    min-width: 0;
  }

  .path-input.pickable > input {
    padding-right: 26px;
  }

  .pi-browse {
    position: absolute;
    right: 3px;
    top: 50%;
    transform: translateY(-50%);
    display: grid;
    place-items: center;
    width: 22px;
    height: calc(100% - 6px);
    min-height: 16px;
    max-height: 22px;
    border-radius: 3px;
    color: var(--text-muted);
    background: transparent;
    cursor: var(--cursor-action);
  }

  .pi-browse:hover:not(:disabled) {
    color: var(--text-primary);
    background: var(--bg-hover);
  }

  .pi-browse:disabled {
    opacity: 0.5;
    cursor: default;
  }
</style>
