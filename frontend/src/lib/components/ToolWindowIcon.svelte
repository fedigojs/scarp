<script lang="ts">
  import type { ToolWindowId } from "../state/toolWindows";

  interface Props {
    id: ToolWindowId;
  }

  let { id }: Props = $props();
</script>

{#if id === "project"}
  <svg
    viewBox="0 0 16 16"
    width="15"
    height="15"
    fill="none"
    stroke="currentColor"
    stroke-width="1.4"
  >
    <path
      d="M1.75 4.25A1 1 0 0 1 2.75 3.25h2.7l1.25 1.4h6.55a1 1 0 0 1 1 1v6.1a1 1 0 0 1-1 1H2.75a1 1 0 0 1-1-1v-7.5Z"
    />
  </svg>
{:else if id === "search"}
  <svg
    viewBox="0 0 16 16"
    width="14"
    height="14"
    fill="none"
    stroke="currentColor"
    stroke-width="1.45"
  >
    <circle cx="7" cy="7" r="4.5" />
    <path d="m10.5 10.5 3.2 3.2" stroke-linecap="round" />
  </svg>
{:else if id === "commit"}
  <svg
    viewBox="0 0 16 16"
    width="15"
    height="15"
    fill="none"
    stroke="currentColor"
    stroke-width="1.4"
  >
    <circle cx="4.5" cy="3.5" r="1.6" />
    <circle cx="4.5" cy="12.5" r="1.6" />
    <circle cx="11.5" cy="6.5" r="1.6" />
    <path d="M4.5 5.1v5.8M4.5 5.5c0 2 7 0 7 2.5" />
  </svg>
{:else if id === "remote"}
  <svg
    viewBox="0 0 16 16"
    width="15"
    height="15"
    fill="none"
    stroke="currentColor"
    stroke-width="1.35"
  >
    <rect x="2" y="2.5" width="12" height="4.2" rx="1" />
    <rect x="2" y="9.3" width="12" height="4.2" rx="1" />
    <circle cx="4.4" cy="4.6" r="0.6" fill="currentColor" />
    <circle cx="4.4" cy="11.4" r="0.6" fill="currentColor" />
    <path d="M8.5 4.6h3.2M8.5 11.4h3.2" stroke-linecap="round" />
  </svg>
{:else if id === "terminal"}
  <svg
    viewBox="0 0 16 16"
    width="14"
    height="14"
    fill="none"
    stroke="currentColor"
    stroke-width="1.4"
  >
    <path d="M2.5 4.5 6.25 8 2.5 11.5M7.5 11.5h6" stroke-linecap="round" stroke-linejoin="round" />
  </svg>
{:else if id === "run"}
  <svg
    viewBox="0 0 16 16"
    width="14"
    height="14"
    fill="none"
    stroke="currentColor"
    stroke-width="1.4"
  >
    <path d="M4.5 3v10l8.5-5-8.5-5Z" stroke-linejoin="round" />
  </svg>
{:else if id === "services"}
  <svg
    viewBox="0 0 16 16"
    width="15"
    height="15"
    fill="none"
    stroke="currentColor"
    stroke-width="1.35"
  >
    <ellipse cx="8" cy="3.75" rx="5" ry="1.75" />
    <path d="M3 3.75v8.5c0 1 2.2 1.75 5 1.75s5-.75 5-1.75v-8.5" />
    <path d="M3 8c0 1 2.2 1.75 5 1.75S13 9 13 8" />
  </svg>
{:else if id === "problems"}
  <svg
    viewBox="0 0 16 16"
    width="15"
    height="15"
    fill="none"
    stroke="currentColor"
    stroke-width="1.35"
  >
    <path d="M8 2.2 14.2 13H1.8L8 2.2Z" stroke-linejoin="round" />
    <path d="M8 6.5v3" stroke-linecap="round" />
    <circle cx="8" cy="11.2" r="0.55" fill="currentColor" stroke="none" />
  </svg>
{:else if id === "gitLog"}
  <svg
    viewBox="0 0 16 16"
    width="15"
    height="15"
    fill="none"
    stroke="currentColor"
    stroke-width="1.4"
  >
    <circle cx="4.5" cy="4" r="1.5" />
    <circle cx="4.5" cy="12" r="1.5" />
    <circle cx="11.5" cy="8" r="1.5" />
    <path d="M4.5 5.5v5M5.8 4.8 10.2 7.2M10.2 8.8 5.8 11.2" />
  </svg>
{:else if id === "activity"}
  <svg
    viewBox="0 0 16 16"
    width="14"
    height="14"
    fill="none"
    stroke="currentColor"
    stroke-width="1.4"
  >
    <polyline
      points="2 9 5 9 7 4 9.5 12 11.5 8 14 8"
      stroke-linecap="round"
      stroke-linejoin="round"
    />
  </svg>
{/if}
