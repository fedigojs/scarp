const AVATAR_PALETTE = [
  { bg: "#20523c", fg: "#7de0a8" },
  { bg: "#213f6e", fg: "#8cb8ff" },
  { bg: "#493163", fg: "#caa6fa" },
  { bg: "#574023", fg: "#edc079" },
  { bg: "#1e4b52", fg: "#7cd8e6" },
  { bg: "#5c2a31", fg: "#f2969f" },
];

/** A project's two-letter badge and its colors, stable for a given name. */
export function projectAvatar(name: string): { initials: string; bg: string; fg: string } {
  let hash = 0;
  for (let i = 0; i < name.length; i++) {
    hash = (hash * 31 + name.charCodeAt(i)) | 0;
  }
  const palette = AVATAR_PALETTE[Math.abs(hash) % AVATAR_PALETTE.length];
  const parts = name.split(/[-_\s.]+/).filter(Boolean);
  let initials = name.slice(0, 2);
  if (parts.length >= 2) {
    initials = parts[0][0] + parts[1][0];
  }
  return { initials: initials.toUpperCase(), ...palette };
}
