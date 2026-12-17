<script lang="ts">
  import { ide } from "../state/ide.svelte";

  /** What the skipped hooks would have guarded: "commit" or "push". */
  let { action }: { action: "commit" | "push" } = $props();
</script>

{#if ide.settings.gitSkipHooks}
  <button
    type="button"
    class="hooks-off"
    title={`Git hooks are switched off in Settings: ${action === "push" ? "pre-push hooks" : "pre-commit and commit-msg hooks"} do not run (--no-verify). Click to change.`}
    onclick={() => ide.openSettings("git")}
  >
    ⚠ Hooks off
  </button>
{/if}

<style>
  .hooks-off {
    height: 20px;
    padding: 0 7px;
    border: 1px solid color-mix(in srgb, var(--orange) 55%, transparent);
    border-radius: 10px;
    background: color-mix(in srgb, var(--orange) 14%, transparent);
    color: var(--orange);
    font-size: 11px;
    white-space: nowrap;
    cursor: var(--cursor-action);
  }
  .hooks-off:hover {
    background: color-mix(in srgb, var(--orange) 24%, transparent);
  }
</style>
