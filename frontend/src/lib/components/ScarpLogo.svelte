<script lang="ts">
  interface Props {
    size?: number;
    class?: string;
  }

  let { size = 16, class: className = "" }: Props = $props();

  // Unique gradient prefix per mounted instance so multiple logos on the same page don't collide.
  const uid = `scarp-logo-${Math.random().toString(36).slice(2, 9)}`;
</script>

<svg
  xmlns="http://www.w3.org/2000/svg"
  viewBox="0 0 200 200"
  width={size}
  height={size}
  fill="none"
  aria-hidden="true"
  class={className}
>
  <defs>
    <linearGradient
      id={`${uid}-top`}
      x1="20"
      y1="20"
      x2="180"
      y2="110"
      gradientUnits="userSpaceOnUse"
    >
      <stop offset="0%" style="stop-color: var(--scarp-logo-top-0, #F6F7F9)" />
      <stop offset="100%" style="stop-color: var(--scarp-logo-top-1, #E6E8ED)" />
    </linearGradient>
    <linearGradient
      id={`${uid}-mid`}
      x1="76"
      y1="84"
      x2="124"
      y2="116"
      gradientUnits="userSpaceOnUse"
    >
      <stop offset="0%" style="stop-color: var(--scarp-logo-mid-0, #6A6F7A)" />
      <stop offset="50%" style="stop-color: var(--scarp-logo-mid-1, #9197A3)" />
      <stop offset="100%" style="stop-color: var(--scarp-logo-mid-2, #AEB3BE)" />
    </linearGradient>
    <linearGradient
      id={`${uid}-bot`}
      x1="20"
      y1="90"
      x2="180"
      y2="180"
      gradientUnits="userSpaceOnUse"
    >
      <stop offset="0%" style="stop-color: var(--scarp-logo-bot-0, #EBEDF1)" />
      <stop offset="100%" style="stop-color: var(--scarp-logo-bot-1, #D7DBE3)" />
    </linearGradient>
  </defs>
  <path d="M 58 107.5 L 115 78.5 L 142 92.5 L 85 121.5 Z" fill={`url(#${uid}-mid)`} />
  <path
    d="M 124 17.5 Q 129 15 134 17.5 L 182 41.5 Q 186 43.5 182 45.5 L 58 107.5 L 20 88.5 Q 15 86 15 80.5 L 15 74 Q 15 68.5 20 66 Z"
    fill={`url(#${uid}-top)`}
  />
  <path
    d="M 76 182.5 Q 71 185 66 182.5 L 18 158.5 Q 14 156.5 18 154.5 L 142 92.5 L 180 111.5 Q 185 114 185 119.5 L 185 126 Q 185 131.5 180 134 Z"
    fill={`url(#${uid}-bot)`}
  />
</svg>
