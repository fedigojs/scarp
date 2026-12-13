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
{:else if id === "debug"}
  <svg
    viewBox="0 0 16 16"
    width="15"
    height="15"
    fill="none"
    stroke="currentColor"
    stroke-width="1.3"
    stroke-linecap="round"
  >
    <rect x="5" y="5" width="6" height="8" rx="3" />
    <path
      d="M6.2 5.2 5.2 3.2M9.8 5.2l1-2M5 8H2.5M13.5 8H11M5.3 11 3 12.5M10.7 11l2.3 1.5M5.3 6.3 3 5M10.7 6.3 13 5M8 7.5v5"
    />
  </svg>
{:else if id === "docker"}
  <svg
    viewBox="0 0 16 16"
    width="15"
    height="15"
    fill="none"
    stroke="currentColor"
    stroke-width="1.3"
  >
    <rect x="2.2" y="6.8" width="2.5" height="2.4" rx="0.3" />
    <rect x="5.4" y="6.8" width="2.5" height="2.4" rx="0.3" />
    <rect x="8.6" y="6.8" width="2.5" height="2.4" rx="0.3" />
    <rect x="5.4" y="3.8" width="2.5" height="2.4" rx="0.3" />
    <rect x="8.6" y="3.8" width="2.5" height="2.4" rx="0.3" />
    <path d="M1.6 10.2h11.6c.4 1.9-1.1 3.5-4.3 3.5H5.2c-2.2 0-3.6-1.3-3.6-3.5Z" />
    <path d="M13.2 9.4c.7-.3 1.2-.8 1.3-1.4-.5-.2-1.1-.1-1.6.2" stroke-linecap="round" />
  </svg>
{:else if id === "database"}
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
    viewBox="0 0 24 24"
    width="15"
    height="15"
    fill="none"
    stroke="currentColor"
    stroke-width="1.7"
    stroke-linecap="round"
    stroke-linejoin="round"
  >
    <rect x="4.2" y="4.2" width="15.6" height="15.6" rx="2.5" transform="rotate(45 12 12)" />
    <circle cx="10" cy="9" r="1.4" />
    <circle cx="10" cy="15" r="1.4" />
    <circle cx="14.5" cy="12" r="1.4" />
    <path d="M10 10.4v3.2M11.2 9.8l2.2 1.4" />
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
