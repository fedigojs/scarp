<script lang="ts">
  // Keeps every database console and table tab mounted (their sessions, text and pending
  // edits survive switching tabs) and shows the active one in the editor area.
  import Dialog from "../ui/Dialog.svelte";
  import DbConsoleTab from "./DbConsoleTab.svelte";
  import DbTableView from "./DbTableView.svelte";
  import { ide } from "../state/ide.svelte";
  import * as DatabaseService from "../../../bindings/scarp/internal/database/service";
  import { dbStore, errText } from "../database/dbStore.svelte";

  const tabs = $derived(
    ide.projects.flatMap((p) =>
      p.tabs
        .filter((t) => t.dbTab)
        .map((t) => ({
          key: `${p.info.root}\u0001${t.id}`,
          tab: t,
          visible:
            p === ide.activeProject &&
            p.activeTabId === t.id &&
            !ide.activeDiff &&
            !ide.activeConflict,
        })),
    ),
  );

  let password = $state("");
  let unlockError = $state("");
  let unlockBusy = $state(false);

  async function submitUnlock() {
    const u = dbStore.unlock;
    if (!u) return;
    unlockBusy = true;
    unlockError = "";
    try {
      await DatabaseService.Unlock(u.conn.id, password);
      dbStore.unlock = null;
      password = "";
      u.retry();
    } catch (err) {
      unlockError = errText(err);
    } finally {
      unlockBusy = false;
    }
  }

  function closeUnlock() {
    dbStore.unlock = null;
    password = "";
    unlockError = "";
  }
</script>

{#each tabs as t (t.key)}
  <div class="db-tab" class:hidden={!t.visible}>
    {#if t.tab.dbTab?.kind === "console"}
      <DbConsoleTab tabId={t.tab.id} info={t.tab.dbTab} active={t.visible} />
    {:else if t.tab.dbTab}
      <DbTableView tabId={t.tab.id} info={t.tab.dbTab} active={t.visible} />
    {/if}
  </div>
{/each}

{#if dbStore.unlock}
  <Dialog
    title="Password for {dbStore.unlock.conn.name}"
    width={400}
    closeOnBackdrop={false}
    onclose={closeUnlock}
    onsubmit={() => void submitUnlock()}
  >
    <div class="dlg-form">
      <label class="dlg-label" for="db-unlock">Password</label>
      <div class="dlg-field">
        <!-- svelte-ignore a11y_autofocus -->
        <input
          id="db-unlock"
          class="dlg-input"
          type="password"
          bind:value={password}
          autocomplete="off"
          autofocus
          onkeydown={(e) => {
            if (e.key === "Enter") {
              e.preventDefault();
              void submitUnlock();
            }
          }}
        />
        <span class="dlg-hint">
          {dbStore.unlock.conn.user}@{dbStore.unlock.conn.host}. Kept in memory until Scarp quits.
        </span>
        {#if unlockError}<span class="dlg-hint err">{unlockError}</span>{/if}
      </div>
    </div>
    {#snippet footer()}
      <button type="button" class="dlg-btn" onclick={closeUnlock}>Cancel</button>
      <button
        type="button"
        class="dlg-btn primary"
        disabled={unlockBusy}
        onclick={() => void submitUnlock()}
      >
        Connect
      </button>
    {/snippet}
  </Dialog>
{/if}

<style>
  .db-tab {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
  }
  .db-tab > :global(*) {
    flex: 1;
    min-height: 0;
  }
  .db-tab.hidden {
    display: none;
  }
  .err {
    color: var(--red);
  }
</style>
