<script lang="ts">
  import { ide, type NotificationItem } from "../state/ide.svelte";

  function runAction(item: NotificationItem, fn: () => void, closeBalloon: boolean) {
    if (closeBalloon) {
      ide.dismissBalloon(item.id);
    }
    item.unread = false;
    fn();
  }
</script>

<!-- PyCharm-style bottom-right Background Progress & Notification Balloons -->
{#if (ide.backgroundTasks.length > 0 || ide.visibleBalloons.length > 0) && !ide.notificationsDrawerOpen}
  <div class="balloon-stack" aria-live="polite">
    {#each ide.backgroundTasks as task (task.id)}
      {@const done = task.progress === 100}
      <div class="balloon progress-balloon" class:done role="status">
        <div class="b-icon" aria-hidden="true">
          {#if done}
            <svg viewBox="0 0 16 16" width="15" height="15" fill="none">
              <circle cx="8" cy="8" r="6.5" fill="rgba(87, 178, 122, 0.18)" stroke="#57b27a" stroke-width="1.3" />
              <path d="M5.1 8.2 7.1 10.2 11 6" stroke="#57b27a" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" />
            </svg>
          {:else}
            <svg class="spin" viewBox="0 0 16 16" width="15" height="15" fill="none">
              <circle cx="8" cy="8" r="6" stroke="rgba(78, 142, 247, 0.22)" stroke-width="1.6" />
              <path d="M8 2a6 6 0 0 1 6 6" stroke="#589df6" stroke-width="1.6" stroke-linecap="round" />
            </svg>
          {/if}
        </div>

        <div class="b-content">
          <div class="b-top">
            <span class="b-title">{task.title}</span>
            {#if task.progress !== null}
              <span class="p-pct">{task.progress}%</span>
            {/if}
          </div>
          {#if task.detail}
            <div class="b-body p-det">{task.detail}</div>
          {/if}
          <div class="p-track" aria-hidden="true">
            {#if task.progress !== null}
              <div class="p-fill" class:done style:width={`${Math.max(4, task.progress)}%`}></div>
            {:else}
              <div class="p-indet"></div>
            {/if}
          </div>
        </div>
      </div>
    {/each}

    {#each ide.visibleBalloons as item (item.id)}
      <div
        class="balloon"
        class:info={item.type === "info"}
        class:success={item.type === "success"}
        class:warning={item.type === "warning"}
        class:error={item.type === "error"}
        role="status"
        onmouseenter={() => ide.pauseBalloonTimer(item.id)}
        onmouseleave={() => ide.resumeBalloonTimer(item.id)}
      >
        <div class="b-icon" aria-hidden="true">
          {#if item.type === "success"}
            <svg viewBox="0 0 16 16" width="15" height="15" fill="none">
              <circle cx="8" cy="8" r="6.5" fill="rgba(87, 178, 122, 0.18)" stroke="#57b27a" stroke-width="1.3" />
              <path d="M5.1 8.2 7.1 10.2 11 6" stroke="#57b27a" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" />
            </svg>
          {:else if item.type === "warning"}
            <svg viewBox="0 0 16 16" width="15" height="15" fill="none">
              <path d="M8 2.2 14.2 13H1.8L8 2.2Z" fill="rgba(229, 192, 123, 0.18)" stroke="#e5c07b" stroke-width="1.3" stroke-linejoin="round" />
              <path d="M8 6.2v3.3M8 11.2v.4" stroke="#e5c07b" stroke-width="1.4" stroke-linecap="round" />
            </svg>
          {:else if item.type === "error"}
            <svg viewBox="0 0 16 16" width="15" height="15" fill="none">
              <circle cx="8" cy="8" r="6.5" fill="rgba(222, 93, 104, 0.2)" stroke="#e06c75" stroke-width="1.3" />
              <path d="M5.7 5.7 10.3 10.3M10.3 5.7 5.7 10.3" stroke="#e06c75" stroke-width="1.4" stroke-linecap="round" />
            </svg>
          {:else}
            <svg viewBox="0 0 16 16" width="15" height="15" fill="none">
              <circle cx="8" cy="8" r="6.5" fill="rgba(74, 136, 240, 0.18)" stroke="#589df6" stroke-width="1.3" />
              <path d="M8 7.3v3.8M8 5v.4" stroke="#589df6" stroke-width="1.5" stroke-linecap="round" />
            </svg>
          {/if}
        </div>

        <div class="b-content">
          <div class="b-top">
            <span class="b-title">{item.title}</span>
            <button
              type="button"
              class="b-close"
              title="Close (kept in Notifications)"
              onclick={() => ide.dismissBalloon(item.id)}
            >
              ×
            </button>
          </div>
          {#if item.body}
            <div class="b-body">{item.body}</div>
          {/if}
          {#if item.actions.length > 0}
            <div class="b-actions">
              {#each item.actions.slice(0, 3) as act (act.label)}
                <button
                  type="button"
                  class="b-link"
                  onclick={() => runAction(item, act.run, true)}
                >
                  {act.label}
                </button>
              {/each}
            </div>
          {/if}
        </div>
      </div>
    {/each}
  </div>
{/if}

<!-- PyCharm-style Notifications Tool Window (right slide-over drawer) -->
{#if ide.notificationsDrawerOpen}
  <button
    type="button"
    class="drawer-backdrop"
    aria-label="Close Notifications"
    onclick={() => (ide.notificationsDrawerOpen = false)}
  ></button>
  <aside class="notif-drawer" aria-label="Notifications">
    <div class="d-hdr">
      <span class="d-title">Notifications</span>
      <div class="d-tools">
        {#if ide.notifications.length > 0}
          <button type="button" class="d-btn" onclick={() => ide.clearNotifications()} title="Clear all notifications">
            Clear All
          </button>
        {/if}
        <button
          type="button"
          class="d-close"
          onclick={() => (ide.notificationsDrawerOpen = false)}
          title="Close Notifications"
        >
          ×
        </button>
      </div>
    </div>

    <div class="d-body">
      {#if ide.notifications.length === 0}
        <div class="d-empty">
          <p>Nothing here yet.</p>
          <span>Git operations (Fetch, Pull, Push, Rebase, Merge, Commit) and background task results appear here.</span>
        </div>
      {:else}
        <div class="d-sec-lbl">Timeline</div>
        {#each ide.notifications as item (item.id)}
          <div
            class="d-card"
            class:info={item.type === "info"}
            class:success={item.type === "success"}
            class:warning={item.type === "warning"}
            class:error={item.type === "error"}
          >
            <div class="b-icon" aria-hidden="true">
              {#if item.type === "success"}
                <svg viewBox="0 0 16 16" width="14" height="14" fill="none">
                  <circle cx="8" cy="8" r="6.5" fill="rgba(87, 178, 122, 0.16)" stroke="#57b27a" stroke-width="1.3" />
                  <path d="M5.1 8.2 7.1 10.2 11 6" stroke="#57b27a" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" />
                </svg>
              {:else if item.type === "warning"}
                <svg viewBox="0 0 16 16" width="14" height="14" fill="none">
                  <path d="M8 2.2 14.2 13H1.8L8 2.2Z" fill="rgba(229, 192, 123, 0.16)" stroke="#e5c07b" stroke-width="1.3" stroke-linejoin="round" />
                  <path d="M8 6.2v3.3M8 11.2v.4" stroke="#e5c07b" stroke-width="1.4" stroke-linecap="round" />
                </svg>
              {:else if item.type === "error"}
                <svg viewBox="0 0 16 16" width="14" height="14" fill="none">
                  <circle cx="8" cy="8" r="6.5" fill="rgba(222, 93, 104, 0.18)" stroke="#e06c75" stroke-width="1.3" />
                  <path d="M5.7 5.7 10.3 10.3M10.3 5.7 5.7 10.3" stroke="#e06c75" stroke-width="1.4" stroke-linecap="round" />
                </svg>
              {:else}
                <svg viewBox="0 0 16 16" width="14" height="14" fill="none">
                  <circle cx="8" cy="8" r="6.5" fill="rgba(74, 136, 240, 0.16)" stroke="#589df6" stroke-width="1.3" />
                  <path d="M8 7.3v3.8M8 5v.4" stroke="#589df6" stroke-width="1.5" stroke-linecap="round" />
                </svg>
              {/if}
            </div>
            <div class="b-content">
              <div class="b-top">
                <span class="b-title">{item.title}</span>
                <span class="d-time">{item.time}</span>
                <button
                  type="button"
                  class="b-close"
                  title="Remove"
                  onclick={() => ide.removeNotification(item.id)}
                >
                  ×
                </button>
              </div>
              {#if item.body}
                <div class="b-body">{item.body}</div>
              {/if}
              {#if item.actions.length > 0}
                <div class="b-actions">
                  {#each item.actions.slice(0, 3) as act (act.label)}
                    <button
                      type="button"
                      class="b-link"
                      onclick={() => {
                        ide.notificationsDrawerOpen = false;
                        runAction(item, act.run, true);
                      }}
                    >
                      {act.label}
                    </button>
                  {/each}
                </div>
              {/if}
            </div>
          </div>
        {/each}
      {/if}
    </div>
  </aside>
{/if}

<style>
  .balloon-stack {
    position: fixed;
    right: 14px;
    bottom: calc(var(--statusbar-h) + 12px);
    z-index: 95;
    display: flex;
    flex-direction: column-reverse;
    gap: 8px;
    width: 356px;
    max-width: calc(100vw - 28px);
    pointer-events: none;
  }

  .balloon {
    pointer-events: auto;
    display: flex;
    align-items: flex-start;
    gap: 10px;
    padding: 10px 12px;
    border-radius: 6px;
    background: #24272f;
    border: 1px solid #3a3f4c;
    box-shadow: 0 10px 28px rgba(0, 0, 0, 0.52), 0 1px 0 rgba(255, 255, 255, 0.04) inset;
    animation: balloon-in 0.16s cubic-bezier(0.16, 1, 0.3, 1);
  }

  .balloon.error {
    background: #2a2024;
    border-color: rgba(224, 108, 117, 0.45);
  }

  .balloon.warning {
    background: #28251e;
    border-color: rgba(229, 192, 123, 0.38);
  }

  .balloon.success {
    border-color: rgba(87, 178, 122, 0.36);
  }

  .balloon.progress-balloon {
    background: #20242d;
    border-color: rgba(78, 142, 247, 0.38);
  }

  .balloon.progress-balloon.done {
    border-color: rgba(87, 178, 122, 0.42);
  }

  .spin {
    animation: scarp-spin 0.85s linear infinite;
  }

  @keyframes scarp-spin {
    from {
      transform: rotate(0deg);
    }
    to {
      transform: rotate(360deg);
    }
  }

  .p-pct {
    font-family: var(--font-mono);
    font-size: 11px;
    font-weight: 600;
    color: #82b4ff;
    flex-shrink: 0;
  }

  .balloon.progress-balloon.done .p-pct {
    color: #57b27a;
  }

  .p-det {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: #9ba5b8;
  }

  .p-track {
    margin-top: 4px;
    width: 100%;
    height: 4px;
    border-radius: 3px;
    background: rgba(255, 255, 255, 0.08);
    overflow: hidden;
    position: relative;
  }

  .p-fill {
    height: 100%;
    border-radius: 3px;
    background: linear-gradient(90deg, #4281ee, #6da8ff);
    transition: width 0.12s linear, background 0.15s ease;
  }

  .p-fill.done {
    background: #57b27a;
  }

  .p-indet {
    position: absolute;
    top: 0;
    bottom: 0;
    width: 36%;
    border-radius: 3px;
    background: linear-gradient(90deg, #4281ee, #6da8ff);
    animation: balloon-indet 1.1s ease-in-out infinite;
  }

  @keyframes balloon-indet {
    0% {
      left: -38%;
    }
    100% {
      left: 105%;
    }
  }

  @keyframes balloon-in {
    from {
      opacity: 0;
      transform: translateY(8px);
    }
    to {
      opacity: 1;
      transform: translateY(0);
    }
  }

  .b-icon {
    flex-shrink: 0;
    margin-top: 1px;
    display: inline-flex;
  }

  .b-content {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .b-top {
    display: flex;
    align-items: flex-start;
    gap: 6px;
  }

  .b-title {
    flex: 1;
    min-width: 0;
    font-size: 12.5px;
    font-weight: 600;
    line-height: 1.3;
    color: #eef1f6;
  }

  .b-close {
    width: 18px;
    height: 18px;
    border-radius: 3px;
    color: var(--text-muted);
    font-size: 14px;
    line-height: 1;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex-shrink: 0;
    margin-top: -1px;
  }

  .b-close:hover {
    background: rgba(255, 255, 255, 0.09);
    color: var(--text-primary);
  }

  .b-body {
    font-size: 11.5px;
    line-height: 1.45;
    color: #b4bccb;
    word-break: break-word;
    display: -webkit-box;
    -webkit-line-clamp: 3;
    line-clamp: 3;
    -webkit-box-orient: vertical;
    overflow: hidden;
    user-select: text;
  }

  .b-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 12px;
    margin-top: 3px;
  }

  .b-link {
    padding: 0;
    font-size: 11.5px;
    font-weight: 500;
    color: #6ca4ff;
    background: transparent;
  }

  .b-link:hover {
    color: #8cb9ff;
    text-decoration: underline;
  }

  .drawer-backdrop {
    position: fixed;
    inset: 0;
    z-index: 88;
    background: transparent;
  }

  .notif-drawer {
    position: fixed;
    top: var(--titlebar-h);
    right: 0;
    bottom: var(--statusbar-h);
    width: 360px;
    max-width: 92vw;
    z-index: 90;
    display: flex;
    flex-direction: column;
    background: #1b1e24;
    border-left: 1px solid var(--border-strong);
    box-shadow: -12px 0 32px rgba(0, 0, 0, 0.45);
  }

  .d-hdr {
    height: 34px;
    padding: 0 10px 0 14px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    border-bottom: 1px solid var(--border-subtle);
    background: #1e2128;
    flex-shrink: 0;
  }

  .d-title {
    font-size: 12px;
    font-weight: 600;
    color: var(--text-primary);
  }

  .d-tools {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }

  .d-btn {
    height: 21px;
    padding: 0 7px;
    border-radius: 3px;
    font-size: 11px;
    color: var(--text-secondary);
  }

  .d-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .d-close {
    width: 22px;
    height: 22px;
    border-radius: 3px;
    font-size: 15px;
    color: var(--text-muted);
  }

  .d-close:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .d-body {
    flex: 1;
    overflow-y: auto;
    padding: 10px;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .d-sec-lbl {
    font-size: 10.5px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: var(--text-muted);
    padding: 0 2px;
  }

  .d-empty {
    padding: 28px 14px;
    text-align: center;
    color: var(--text-muted);
    font-size: 12px;
  }

  .d-empty p {
    margin: 0 0 6px;
    color: var(--text-secondary);
    font-weight: 500;
  }

  .d-empty span {
    font-size: 11.5px;
    line-height: 1.5;
  }

  .d-card {
    display: flex;
    align-items: flex-start;
    gap: 9px;
    padding: 9px 10px;
    border-radius: 5px;
    background: #23262e;
    border: 1px solid #2e323d;
  }

  .d-card.error {
    border-color: rgba(224, 108, 117, 0.36);
    background: #282024;
  }

  .d-card.warning {
    border-color: rgba(229, 192, 123, 0.3);
  }

  .d-time {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-muted);
    flex-shrink: 0;
    margin-top: 2px;
  }
</style>
