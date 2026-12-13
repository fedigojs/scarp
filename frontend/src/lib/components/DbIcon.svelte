<script lang="ts" module>
  export type DbIconName =
    | "refresh"
    | "plus"
    | "minus"
    | "console"
    | "run"
    | "run-all"
    | "stop"
    | "commit"
    | "rollback"
    | "revert"
    | "preview"
    | "submit"
    | "duplicate"
    | "first"
    | "prev"
    | "next"
    | "last"
    | "copy"
    | "edit"
    | "disconnect"
    | "databases"
    | "collapse"
    | "filter"
    | "history"
    | "new-console"
    | "table";
</script>

<script lang="ts">
  // Small line icons for the database tool's toolbars (16×16, drawn with currentColor).
  let { name, size = 15 }: { name: DbIconName; size?: number } = $props();
</script>

<svg
  width={size}
  height={size}
  viewBox="0 0 16 16"
  fill="none"
  stroke="currentColor"
  stroke-width="1.4"
  stroke-linecap="round"
  stroke-linejoin="round"
  aria-hidden="true"
>
  {#if name === "refresh"}
    <path d="M13 8a5 5 0 1 1-1.5-3.6" />
    <path d="M13 2.5v3h-3" />
  {:else if name === "plus"}
    <path d="M8 3v10M3 8h10" />
  {:else if name === "minus"}
    <path d="M3 8h10" />
  {:else if name === "console" || name === "new-console"}
    <rect x="2" y="3" width="12" height="10" rx="1.5" />
    <path d="M4.5 6.5 6.5 8l-2 1.5M8 10h3" />
    {#if name === "new-console"}<path d="M12.5 1v3M11 2.5h3" />{/if}
  {:else if name === "run"}
    <path d="M5 3.5v9l7-4.5z" fill="currentColor" stroke="none" />
  {:else if name === "run-all"}
    <path d="M3 3.5v9l5.5-4.5zM8.5 3.5v9l5.5-4.5z" fill="currentColor" stroke="none" />
  {:else if name === "stop"}
    <rect x="4" y="4" width="8" height="8" rx="1" fill="currentColor" stroke="none" />
  {:else if name === "commit" || name === "submit"}
    <path d="m3 8.5 3 3 7-7" />
  {:else if name === "rollback" || name === "revert"}
    <path d="M5 4 2.5 6.5 5 9" />
    <path d="M2.5 6.5H10a3.5 3.5 0 0 1 0 7H7" />
  {:else if name === "preview"}
    <path d="M1.5 8S4 3.5 8 3.5 14.5 8 14.5 8 12 12.5 8 12.5 1.5 8 1.5 8z" />
    <circle cx="8" cy="8" r="2" />
  {:else if name === "duplicate" || name === "copy"}
    <rect x="5" y="5" width="8.5" height="8.5" rx="1.2" />
    <path d="M3 10.5V3.2A.7.7 0 0 1 3.7 2.5H10.5" />
  {:else if name === "first"}
    <path d="M4 3.5v9M12 3.5 7 8l5 4.5" />
  {:else if name === "prev"}
    <path d="M10 3.5 5.5 8l4.5 4.5" />
  {:else if name === "next"}
    <path d="M6 3.5 10.5 8 6 12.5" />
  {:else if name === "last"}
    <path d="M12 3.5v9M4 3.5 9 8l-5 4.5" />
  {:else if name === "edit"}
    <path d="M10.5 2.5 13.5 5.5 6 13H3v-3z" />
  {:else if name === "disconnect"}
    <path d="M6 10 3.5 12.5M10 6l2.5-2.5M5 7l4 4M7.5 4.5 11.5 8.5 9.5 10.5 5.5 6.5z" />
  {:else if name === "databases"}
    <ellipse cx="8" cy="4" rx="5" ry="2" />
    <path d="M3 4v8c0 1.1 2.2 2 5 2s5-.9 5-2V4M3 8c0 1.1 2.2 2 5 2s5-.9 5-2" />
  {:else if name === "collapse"}
    <path d="M4 6.5 8 3l4 3.5M4 13l4-3.5 4 3.5" />
  {:else if name === "table"}
    <rect x="2" y="3" width="12" height="10" rx="1.2" />
    <path d="M2 6.5h12M6 6.5V13M10 6.5V13" />
  {:else if name === "filter"}
    <path d="M2.5 3h11L9.5 8v4.5l-3 1.5V8z" />
  {:else if name === "history"}
    <path d="M2.5 8a5.5 5.5 0 1 0 1.6-3.9M2.5 2.5v2.5H5" />
    <path d="M8 5v3.2l2.2 1.4" />
  {/if}
</svg>
