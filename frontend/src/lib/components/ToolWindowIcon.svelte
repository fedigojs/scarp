<script lang="ts">
  import type { ToolWindowId } from "../state/toolWindows";
  import Icon from "../icons/Icon.svelte";
  import type { IconId } from "../icons/ids";

  interface Props {
    id: ToolWindowId;
  }

  let { id }: Props = $props();

  // Tool window ids that are named differently in icon packs.
  const ICON: Partial<Record<ToolWindowId, IconId>> = {
    commit: "changes",
    gitLog: "git",
  };

  let name = $derived<IconId>(ICON[id] ?? (id as IconId));
</script>

<Icon {name} size={16} />
