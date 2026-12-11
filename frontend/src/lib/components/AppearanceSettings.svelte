<script lang="ts">
  import { ide } from "../state/ide.svelte";
  import { DARK_PRESETS, LIGHT_PRESETS, findPreset, type ThemeKind } from "../theme/presets";
  import { isHexColor, resolveTheme, theme, type ThemeMode } from "../theme/theme.svelte";
  import type { ThemeColors } from "../../../bindings/scarp/internal/workspace/models";

  type ColorKey = keyof ThemeColors;

  const MODES: { id: ThemeMode; label: string }[] = [
    { id: "system", label: "System" },
    { id: "light", label: "Light" },
    { id: "dark", label: "Dark" },
  ];

  const COLOR_ROWS: { key: ColorKey; label: string }[] = [
    { key: "background", label: "Background" },
    { key: "foreground", label: "Foreground" },
    { key: "accent", label: "Accent" },
  ];

  let s = $derived(ide.settings);
  let previewOpen = $state<Record<ThemeKind, boolean>>({ light: false, dark: false });
  // Hex text typed but not yet valid, keyed by "<kind>.<color>".
  let drafts = $state<Record<string, string>>({});

  function presetId(kind: ThemeKind): string {
    return kind === "dark" ? s.darkTheme : s.lightTheme;
  }

  function overrides(kind: ThemeKind): ThemeColors {
    const o = kind === "dark" ? s.darkThemeColors : s.lightThemeColors;
    return o ?? { background: "", foreground: "", accent: "" };
  }

  function resolved(kind: ThemeKind) {
    return resolveTheme(findPreset(presetId(kind), kind), overrides(kind));
  }

  function setPreset(kind: ThemeKind, id: string) {
    // A new preset starts from its own colors.
    const clear = { background: "", foreground: "", accent: "" };
    if (kind === "dark") void ide.saveSettings({ darkTheme: id, darkThemeColors: clear });
    else void ide.saveSettings({ lightTheme: id, lightThemeColors: clear });
  }

  function setColor(kind: ThemeKind, key: ColorKey, value: string) {
    const preset = findPreset(presetId(kind), kind);
    const v = value.toLowerCase();
    const next = { ...overrides(kind), [key]: v === preset[key] ? "" : v };
    if (kind === "dark") void ide.saveSettings({ darkThemeColors: next });
    else void ide.saveSettings({ lightThemeColors: next });
  }

  function onHexInput(kind: ThemeKind, key: ColorKey, raw: string) {
    const id = `${kind}.${key}`;
    const v = raw.trim().startsWith("#") ? raw.trim() : `#${raw.trim()}`;
    if (isHexColor(v)) {
      delete drafts[id];
      setColor(kind, key, v);
    } else {
      drafts[id] = raw;
    }
  }

  function isOverridden(kind: ThemeKind): boolean {
    const o = overrides(kind);
    return !!(o.background || o.foreground || o.accent);
  }

  function resetColors(kind: ThemeKind) {
    setPreset(kind, presetId(kind));
  }

  const PREVIEW_LINES = [
    [["comment", "// Scarp theme preview"]],
    [["keyword", "import"], ["punctuation", " { "], ["fg", "useState"], ["punctuation", " } "], ["keyword", "from"], ["string", ' "react"'], ["punctuation", ";"]],
    [],
    [["keyword", "type"], ["type", " Theme"], ["operator", " = "], ["string", '"light"'], ["operator", " | "], ["string", '"dark"'], ["punctuation", ";"]],
    [],
    [["keyword", "export function"], ["func", " toggle"], ["punctuation", "("], ["fg", "current"], ["punctuation", ": "], ["type", "Theme"], ["punctuation", ") {"]],
    [["fg", "  "], ["keyword", "const"], ["fg", " delay"], ["operator", " = "], ["number", "120"], ["punctuation", ";"]],
    [["fg", "  "], ["keyword", "return"], ["fg", " current"], ["operator", " === "], ["string", '"dark"'], ["operator", " ? "], ["string", '"light"'], ["operator", " : "], ["string", '"dark"'], ["punctuation", ";"]],
    [["punctuation", "}"]],
  ] as const;
</script>

<div class="sec-title">Appearance</div>

<div class="row">
  <div class="r-info">
    <div class="r-lbl">Theme</div>
    <div class="r-desc">Use light, dark, or match your system.</div>
  </div>
  <div class="seg" role="radiogroup" aria-label="Theme mode">
    {#each MODES as m (m.id)}
      <button
        type="button"
        role="radio"
        aria-checked={s.themeMode === m.id}
        class="seg-btn"
        class:active={s.themeMode === m.id}
        onclick={() => void ide.saveSettings({ themeMode: m.id })}
      >
        {m.label}
      </button>
    {/each}
  </div>
</div>

{#each ["light", "dark"] as const as kind (kind)}
  {@const t = resolved(kind)}
  {@const presets = kind === "dark" ? DARK_PRESETS : LIGHT_PRESETS}
  <div class="group-hdr">
    <span>{kind === "dark" ? "Dark Theme" : "Light Theme"}</span>
    {#if theme.kind === kind}<span class="in-use">In use</span>{/if}
    {#if isOverridden(kind)}
      <button type="button" class="reset" onclick={() => resetColors(kind)}>Reset colors</button>
    {/if}
  </div>
  <div class="card">
    <div class="c-row">
      <span class="c-lbl">Preset</span>
      <select
        class="preset-select"
        value={presetId(kind)}
        onchange={(e) => setPreset(kind, (e.currentTarget as HTMLSelectElement).value)}
      >
        {#each presets as p (p.id)}
          <option value={p.id}>{p.name}</option>
        {/each}
      </select>
    </div>

    {#each COLOR_ROWS as row (row.key)}
      {@const draftKey = `${kind}.${row.key}`}
      <div class="c-row">
        <span class="c-lbl">{row.label}</span>
        <div class="color-field">
          <label class="swatch" style:background={t[row.key]} title="Pick {row.label.toLowerCase()} color">
            <input
              type="color"
              value={t[row.key]}
              onchange={(e) => setColor(kind, row.key, (e.currentTarget as HTMLInputElement).value)}
            />
          </label>
          <span class="hash">#</span>
          <input
            class="hex"
            spellcheck="false"
            maxlength="7"
            value={drafts[draftKey] ?? t[row.key].slice(1).toUpperCase()}
            oninput={(e) => onHexInput(kind, row.key, (e.currentTarget as HTMLInputElement).value)}
            onblur={() => delete drafts[draftKey]}
          />
        </div>
      </div>
    {/each}

    <button
      type="button"
      class="c-row preview-toggle"
      aria-expanded={previewOpen[kind]}
      onclick={() => (previewOpen[kind] = !previewOpen[kind])}
    >
      <span>Code Preview</span>
      <svg class:open={previewOpen[kind]} viewBox="0 0 16 16" width="10" height="10" fill="none" stroke="currentColor" stroke-width="1.6">
        <path d="M6 3.5 10.5 8 6 12.5" stroke-linecap="round" stroke-linejoin="round" />
      </svg>
    </button>

    {#if previewOpen[kind]}
      <pre class="preview" style:background={t.background} style:color={t.foreground}>{#each PREVIEW_LINES as line, i (i)}<span class="ln" style:color={t.muted}>{i + 1}</span>{#each line as [role, text], j (j)}<span style:color={role === "fg" ? t.foreground : t.syntax[role]}>{text}</span>{/each}
{/each}</pre>
    {/if}
  </div>
{/each}

<style>
  .sec-title {
    font-size: 13.5px;
    font-weight: 600;
    color: var(--text-primary);
    padding-bottom: 6px;
    border-bottom: 1px solid var(--border-strong);
    margin-bottom: 2px;
  }

  .row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
    padding: 5px 0;
  }

  .r-info {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .r-lbl {
    font-size: 12px;
    color: var(--text-primary);
  }

  .r-desc {
    font-size: 11px;
    color: var(--text-muted);
  }

  .seg {
    display: inline-flex;
    padding: 2px;
    gap: 2px;
    border-radius: 7px;
    background: var(--bg-bar);
    border: 1px solid var(--border-subtle);
  }

  .seg-btn {
    height: 22px;
    padding: 0 12px;
    border-radius: 5px;
    font-size: 11.5px;
    color: var(--text-secondary);
  }

  .seg-btn:hover {
    color: var(--text-primary);
  }

  .seg-btn.active {
    background: var(--bg-active);
    color: var(--text-primary);
  }

  .group-hdr {
    flex-shrink: 0;
    display: flex;
    align-items: center;
    gap: 8px;
    margin-top: 10px;
    font-size: 12.5px;
    font-weight: 600;
    color: var(--text-primary);
  }

  .in-use {
    font-size: 10px;
    font-weight: 500;
    padding: 1px 6px;
    border-radius: 8px;
    background: var(--accent-soft);
    color: var(--accent-text);
  }

  .reset {
    margin-left: auto;
    font-size: 11px;
    font-weight: 400;
    color: var(--text-muted);
  }

  .reset:hover {
    color: var(--text-primary);
  }

  .card {
    flex-shrink: 0;
    border: 1px solid var(--border-strong);
    border-radius: 10px;
    overflow: hidden;
  }

  .c-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    min-height: 40px;
    padding: 0 8px 0 12px;
    border-bottom: 1px solid var(--border-subtle);
    width: 100%;
    font-size: 12px;
    color: var(--text-primary);
  }

  .c-row:last-child {
    border-bottom: none;
  }

  .preset-select {
    height: 26px;
    min-width: 150px;
    padding: 0 22px 0 10px;
    border-radius: 13px;
    border: none;
    background-color: var(--bg-hover);
    color: var(--text-secondary);
    font-size: 12px;
    outline: none;
    cursor: pointer;
  }

  .preset-select:hover {
    color: var(--text-primary);
  }

  .color-field {
    display: flex;
    align-items: center;
    gap: 2px;
    height: 26px;
    width: 120px;
    padding: 0 8px 0 4px;
    border-radius: 13px;
    border: 1px solid var(--border-strong);
  }

  .swatch {
    position: relative;
    width: 18px;
    height: 18px;
    border-radius: 5px;
    margin-right: 6px;
    box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--text-primary) 18%, transparent);
    cursor: pointer;
    flex-shrink: 0;
  }

  .swatch input {
    position: absolute;
    inset: 0;
    opacity: 0;
    cursor: pointer;
  }

  .hash {
    color: var(--text-muted);
    font-size: 12px;
  }

  .hex {
    width: 100%;
    min-width: 0;
    border: none;
    background: transparent;
    font-family: var(--font-mono);
    font-size: 12px;
    color: var(--text-primary);
    outline: none;
    user-select: text;
  }

  .preview-toggle {
    justify-content: flex-start;
    gap: 6px;
    color: var(--text-muted);
    font-size: 11.5px;
  }

  .preview-toggle:hover {
    color: var(--text-primary);
  }

  .preview-toggle svg {
    transition: transform 0.12s ease;
  }

  .preview-toggle svg.open {
    transform: rotate(90deg);
  }

  .preview {
    margin: 0;
    padding: 10px 12px;
    font-family: var(--font-mono);
    font-size: 11.5px;
    line-height: 1.6;
    overflow-x: auto;
  }

  .ln {
    display: inline-block;
    width: 22px;
    user-select: none;
  }
</style>
