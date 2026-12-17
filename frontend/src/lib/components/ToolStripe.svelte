<script lang="ts">
  import { ide } from "../state/ide.svelte";
  import { beginToolPress, toolDrag } from "../state/toolDrag.svelte";
  import {
    STRIPES,
    STRIPE_LABELS,
    TOOL_TITLES,
    type Side,
    type StripeId,
    type ToolWindowId,
  } from "../state/toolWindows";
  import { openToolbarSettings, setButtonHidden } from "../state/toolbarMenu.svelte";
  import { isHidden, shortLabel, TOOL_STRIPE_BAR } from "../state/toolbarPrefs";
  import ContextMenu, { type ContextMenuItem } from "./ContextMenu.svelte";
  import ToolWindowIcon from "./ToolWindowIcon.svelte";

  interface Props {
    side: Side;
    isActive: (id: ToolWindowId) => boolean;
    badge: (id: ToolWindowId) => number;
    onActivate: (id: ToolWindowId) => void;
  }

  let { side, isActive, badge, onActivate }: Props = $props();

  let groups = $derived<StripeId[]>(
    side === "left" ? ["leftTop", "leftBottom"] : ["rightTop", "rightBottom"],
  );

  /** The button right-clicked, or null for the empty stripe. */
  let menu = $state<{ x: number; y: number; id: ToolWindowId | null } | null>(null);

  function openStripeSettings() {
    const items = STRIPES.flatMap((s) => ide.toolLayout[s]).map((id) => ({
      id,
      label: shortLabel(TOOL_TITLES[id]),
    }));
    openToolbarSettings("Tool Window Bars", [
      { bar: TOOL_STRIPE_BAR, title: "Tool Windows", items },
    ]);
  }

  let menuItems = $derived.by<ContextMenuItem[]>(() => {
    if (!menu) return [];
    const id = menu.id;
    const custom = ide.settings.toolbarCustomize;
    const settingsItem = { label: "Toolbar Settings…", action: openStripeSettings };
    if (!id) return [settingsItem];
    const current = STRIPES.find((s) => ide.toolLayout[s].includes(id));
    return [
      ...(custom
        ? [
            {
              label: `Hide "${shortLabel(TOOL_TITLES[id])}"`,
              action: () => setButtonHidden(TOOL_STRIPE_BAR, id, true),
            },
            { divider: true },
          ]
        : []),
      ...STRIPES.map((s) => ({
        label: `Move to ${STRIPE_LABELS[s]}`,
        disabled: s === current,
        action: () => ide.moveToolWindow(id, s, ide.toolLayout[s].length),
      })),
      { divider: true },
      {
        label: "Reset Tool Window Layout & Button Order",
        action: () => void ide.resetToolWindowLayout(),
      },
      ...(custom ? [settingsItem] : []),
    ];
  });

  function onRailContextMenu(e: MouseEvent) {
    if (!ide.settings.toolbarCustomize || e.defaultPrevented) return;
    e.preventDefault();
    menu = { x: e.clientX, y: e.clientY, id: null };
  }

  function showMarker(stripe: StripeId, index: number): boolean {
    return toolDrag.target?.stripe === stripe && toolDrag.target.index === index;
  }
</script>

<nav
  oncontextmenu={onRailContextMenu}
  class="rail"
  class:right={side === "right"}
  data-tool-rail={side}
  aria-label={`Tool Windows (${side})`}
>
  {#each groups as stripe, gi (stripe)}
    {#if gi === 1}
      <div class="rail-spacer"></div>
    {/if}
    <div
      class="group"
      class:drop-target={toolDrag.active && toolDrag.target?.stripe === stripe}
      class:dragging={toolDrag.active}
      data-stripe={stripe}
      aria-label={STRIPE_LABELS[stripe]}
      role="group"
    >
      {#each ide.toolLayout[stripe] as id, i (id)}
        {@const count = badge(id)}
        {#if showMarker(stripe, i)}
          <div class="drop-marker"></div>
        {/if}
        <button
          type="button"
          class="rail-btn"
          class:active={isActive(id)}
          class:being-dragged={toolDrag.id === id}
          class:tb-hidden={isHidden(ide.settings, TOOL_STRIPE_BAR, id)}
          title={TOOL_TITLES[id]}
          data-tool-id={id}
          onpointerdown={(e) =>
            beginToolPress(e, id, (t) => ide.moveToolWindow(id, t.stripe, t.index))}
          onclick={() => onActivate(id)}
          oncontextmenu={(e) => {
            e.preventDefault();
            menu = { x: e.clientX, y: e.clientY, id };
          }}
        >
          <ToolWindowIcon {id} />
          {#if count > 0}
            <span class="rail-badge">{count > 99 ? "99" : count}</span>
          {/if}
        </button>
      {/each}
      {#if showMarker(stripe, ide.toolLayout[stripe].length)}
        <div class="drop-marker"></div>
      {/if}
    </div>
  {/each}
</nav>

{#if menu}
  <ContextMenu x={menu.x} y={menu.y} items={menuItems} onClose={() => (menu = null)} />
{/if}

<style>
  .rail {
    width: var(--rail-w);
    background: var(--bg-bar);
    border-right: 1px solid var(--border-subtle);
    display: flex;
    flex-direction: column;
    align-items: center;
    padding: 6px 0;
    flex-shrink: 0;
  }

  .rail.right {
    border-right: none;
    border-left: 1px solid var(--border-subtle);
  }

  .group {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 4px;
    width: 100%;
    border-radius: var(--radius-sm);
  }

  /* While dragging, an empty group still needs room to receive a drop. */
  .group.dragging {
    min-height: 30px;
    outline: 1px dashed var(--border-strong);
    outline-offset: -3px;
  }

  .group.drop-target {
    outline-color: var(--accent-fill);
  }

  .rail-spacer {
    flex: 1;
    min-height: 8px;
  }

  .drop-marker {
    width: 22px;
    height: 2px;
    border-radius: 1px;
    background: var(--accent-fill);
    flex-shrink: 0;
  }

  .rail-btn {
    width: 26px;
    height: 26px;
    border-radius: var(--radius-sm);
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: var(--text-muted);
    position: relative;
    touch-action: none;
  }

  .rail-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .rail-btn.active {
    background: var(--bg-active);
    color: var(--accent-text);
  }

  .rail-btn.being-dragged {
    opacity: 0.35;
  }

  .rail-badge {
    position: absolute;
    right: -1px;
    bottom: -1px;
    min-width: 13px;
    height: 13px;
    padding: 0 3px;
    border-radius: 2px;
    background: var(--accent-fill);
    color: var(--on-accent);
    font-family: var(--font-mono);
    font-size: 8.5px;
    font-weight: 700;
    line-height: 13px;
    text-align: center;
  }
</style>
