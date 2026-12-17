<script lang="ts">
  import { keys } from "../ui/keys";
  import { ide } from "../state/ide.svelte";
  import { confirmDelete } from "../state/confirm.svelte";
  import type { ThemeKind } from "../theme/presets";
  import { themes, CUSTOM_THEME_PREFIX } from "../theme/registry.svelte";
  import { icons } from "../icons/icons.svelte";
  import { ICON_IDS } from "../icons/ids";
  import Icon from "../icons/Icon.svelte";
  import * as AppearanceService from "../../../bindings/scarp/internal/appearance/service";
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
    return resolveTheme(themes.find(presetId(kind), kind), overrides(kind));
  }

  function setPreset(kind: ThemeKind, id: string) {
    // A new preset starts from its own colors.
    const clear = { background: "", foreground: "", accent: "" };
    if (kind === "dark") void ide.saveSettings({ darkTheme: id, darkThemeColors: clear });
    else void ide.saveSettings({ lightTheme: id, lightThemeColors: clear });
  }

  function setColor(kind: ThemeKind, key: ColorKey, value: string) {
    const preset = themes.find(presetId(kind), kind);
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

  const CLEAR: ThemeColors = { background: "", foreground: "", accent: "" };

  /** The family both variants belong to, or "" when they are mixed. */
  let currentFamily = $derived.by(() => {
    const l = themes.find(s.lightTheme, "light");
    const d = themes.find(s.darkTheme, "dark");
    if (l.family === d.family) return l.family;
    // A one-variant family keeps the default of the other kind.
    const famD = themes.families.find((f) => f.id === d.family);
    if (famD && !famD.light && l.id === "default-light") return d.family;
    const famL = themes.families.find((f) => f.id === l.family);
    return famL && !famL.dark && d.id === "default-dark" ? l.family : "";
  });

  function setFamily(id: string) {
    const fam = themes.families.find((f) => f.id === id);
    if (!fam) return;
    void ide.saveSettings({
      darkTheme: fam.dark?.id ?? "default-dark",
      lightTheme: fam.light?.id ?? "default-light",
      darkThemeColors: { ...CLEAR },
      lightThemeColors: { ...CLEAR },
    });
  }

  function isOverridden(kind: ThemeKind): boolean {
    const o = overrides(kind);
    return !!(o.background || o.foreground || o.accent);
  }

  async function resetColors(kind: ThemeKind) {
    const ok = await confirmDelete({
      title: "Reset Colors",
      message: `Discard your custom ${kind} theme colors and go back to the preset?`,
      confirmLabel: "Reset",
    });
    if (!ok) return;
    setPreset(kind, presetId(kind));
  }

  let iconPackValue = $derived(icons.resolve(s.iconPack ?? "") ? (s.iconPack ?? "") : "");

  function openFolder(which: "themes" | "icons") {
    const call =
      which === "themes" ? AppearanceService.OpenThemesFolder : AppearanceService.OpenIconsFolder;
    call().catch((err: unknown) => ide.notify(`Could not open the folder: ${String(err)}`));
  }

  let problems = $derived([...themes.errors, ...icons.errors]);
  let customThemeCount = $derived(
    themes.families.filter((f) => f.id.startsWith(CUSTOM_THEME_PREFIX)).length,
  );

  const PREVIEW_LINES = [
    [["comment", "// Scarp theme preview"]],
    [
      ["keyword", "import"],
      ["punctuation", " { "],
      ["fg", "useState"],
      ["punctuation", " } "],
      ["keyword", "from"],
      ["string", ' "react"'],
      ["punctuation", ";"],
    ],
    [],
    [
      ["keyword", "type"],
      ["type", " Theme"],
      ["operator", " = "],
      ["string", '"light"'],
      ["operator", " | "],
      ["string", '"dark"'],
      ["punctuation", ";"],
    ],
    [],
    [
      ["keyword", "export function"],
      ["func", " toggle"],
      ["punctuation", "("],
      ["fg", "current"],
      ["punctuation", ": "],
      ["type", "Theme"],
      ["punctuation", ") {"],
    ],
    [
      ["fg", "  "],
      ["keyword", "const"],
      ["fg", " delay"],
      ["operator", " = "],
      ["number", "120"],
      ["punctuation", ";"],
    ],
    [
      ["fg", "  "],
      ["keyword", "return"],
      ["fg", " current"],
      ["operator", " === "],
      ["string", '"dark"'],
      ["operator", " ? "],
      ["string", '"light"'],
      ["operator", " : "],
      ["string", '"dark"'],
      ["punctuation", ";"],
    ],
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

<div class="row">
  <div class="r-info">
    <div class="r-lbl">Color Theme</div>
    <div class="r-desc">Sets both the light and the dark variant. Fine-tune each one below.</div>
  </div>
  <select
    class="family-select"
    value={currentFamily}
    onchange={(e) => setFamily((e.currentTarget as HTMLSelectElement).value)}
  >
    {#if !currentFamily}<option value="">Custom</option>{/if}
    {#each themes.families as f (f.id)}
      <option value={f.id}>
        {f.name}{f.light ? (f.dark ? "" : " (light only)") : " (dark only)"}{f.id.startsWith(
          CUSTOM_THEME_PREFIX,
        )
          ? " — custom"
          : ""}
      </option>
    {/each}
  </select>
</div>

<div class="row">
  <div class="r-info">
    <div class="r-lbl">Icon Pack</div>
    <div class="r-desc">
      Each color theme brings its own icons. Pick a pack here to use it with every theme.
    </div>
  </div>
  <select
    class="family-select"
    value={iconPackValue}
    onchange={(e) =>
      void ide.saveSettings({ iconPack: (e.currentTarget as HTMLSelectElement).value })}
  >
    <option value="">Match Theme ({icons.themeDefault.name})</option>
    {#each icons.packs as p (p.id)}
      <option value={p.id}>{p.name}{p.builtIn ? "" : " — custom"}</option>
    {/each}
  </select>
</div>

<div class="icon-strip" aria-label="Icons of the {icons.active.name} pack">
  {#each ICON_IDS as id (id)}
    <span class="icon-cell" class:fallback={!icons.has(icons.active, id)} title={id}>
      <Icon name={id} size={16} />
    </span>
  {/each}
</div>

<div class="sub-title">Custom Themes &amp; Icons</div>

<div class="row">
  <div class="r-info">
    <div class="r-lbl">Themes Folder</div>
    <div class="r-desc">
      {customThemeCount === 0
        ? "Add a .json theme file here; it appears in Color Theme right away."
        : `${customThemeCount} custom theme${customThemeCount === 1 ? "" : "s"} loaded.`}
      {#if themes.dir}<span class="path">{themes.dir}</span>{/if}
    </div>
  </div>
  <button type="button" class="folder-btn" onclick={() => openFolder("themes")}>
    Open Themes Folder
  </button>
</div>

<div class="row">
  <div class="r-info">
    <div class="r-lbl">Icons Folder</div>
    <div class="r-desc">
      {icons.userPacks.length === 0
        ? "Add a folder with manifest.json and SVG files; it appears in Icon Pack right away."
        : `${icons.userPacks.length} custom icon pack${icons.userPacks.length === 1 ? "" : "s"} loaded.`}
      {#if icons.dir}<span class="path">{icons.dir}</span>{/if}
    </div>
  </div>
  <button type="button" class="folder-btn" onclick={() => openFolder("icons")}>
    Open Icons Folder
  </button>
</div>

{#if problems.length > 0}
  <div class="problems" role="alert">
    <div class="p-title">
      {problems.length === 1 ? "1 file was not loaded" : `${problems.length} problems found`}
    </div>
    {#each problems as p, i (i)}
      <div class="p-row"><span class="p-file">{p.file}</span> {p.message}</div>
    {/each}
  </div>
{/if}

<div class="sub-title">Interface</div>

<div class="row">
  <div class="r-info">
    <div class="r-lbl">UI Scale</div>
    <div class="r-desc">{keys("Adjust interface sizing (shortcuts: ⌘+, ⌘-, ⌘0).")}</div>
  </div>
  <select
    class="family-select"
    value={String(s.uiScale || 100)}
    onchange={(e) =>
      void ide.saveSettings({ uiScale: Number((e.currentTarget as HTMLSelectElement).value) })}
  >
    <option value="90">90% (Compact)</option>
    <option value="95">95%</option>
    <option value="100">100% (Default)</option>
    <option value="105">105%</option>
    <option value="110">110% (Large)</option>
    <option value="115">115%</option>
    <option value="120">120%</option>
    <option value="125">125%</option>
  </select>
</div>

<div class="row">
  <div class="r-info">
    <div class="r-lbl">Show File Tabs in Multiple Rows</div>
    <div class="r-desc">
      Wrap open editor tabs onto multiple rows so all open files stay visible at once.
    </div>
  </div>
  <input
    type="checkbox"
    checked={s.multiRowTabs}
    onchange={(e) =>
      void ide.saveSettings({ multiRowTabs: (e.currentTarget as HTMLInputElement).checked })}
  />
</div>

<div class="row">
  <div class="r-info">
    <div class="r-lbl">Customizable Toolbars</div>
    <div class="r-desc">
      Right-click a toolbar or tool window button to hide it, or empty space on a toolbar for
      Toolbar Settings, where hidden buttons come back. Drag a Git button of the title bar into its
      middle to move the Git buttons to the center. Turned off, every button shows again.
    </div>
  </div>
  <input
    type="checkbox"
    checked={s.toolbarCustomize}
    onchange={(e) =>
      void ide.saveSettings({ toolbarCustomize: (e.currentTarget as HTMLInputElement).checked })}
  />
</div>

<div class="sub-title">Customize</div>

{#each ["light", "dark"] as const as kind (kind)}
  {@const t = resolved(kind)}
  {@const presets = themes.presets(kind)}
  <div class="group-hdr">
    <span>{kind === "dark" ? "Dark Theme" : "Light Theme"}</span>
    {#if theme.kind === kind}<span class="in-use">In use</span>{/if}
    {#if isOverridden(kind)}
      <button type="button" class="reset" onclick={() => void resetColors(kind)}>
        Reset colors
      </button>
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
          <label
            class="swatch"
            style:background={t[row.key]}
            title="Pick {row.label.toLowerCase()} color"
          >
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
      <svg
        class:open={previewOpen[kind]}
        viewBox="0 0 16 16"
        width="10"
        height="10"
        fill="none"
        stroke="currentColor"
        stroke-width="1.6"
      >
        <path d="M6 3.5 10.5 8 6 12.5" stroke-linecap="round" stroke-linejoin="round" />
      </svg>
    </button>

    {#if previewOpen[kind]}
      <pre
        class="preview"
        style:background={t.background}
        style:color={t.foreground}>{#each PREVIEW_LINES as line, i (i)}<span
            class="ln"
            style:color={t.muted}>{i + 1}</span
          >{#each line as [role, text], j (j)}<span
              style:color={role === "fg" ? t.foreground : t.syntax[role]}>{text}</span
            >{/each}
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

  .sub-title {
    flex-shrink: 0;
    margin-top: 10px;
    padding-bottom: 4px;
    font-size: 11px;
    font-weight: 600;
    letter-spacing: 0.04em;
    text-transform: uppercase;
    color: var(--text-muted);
    border-bottom: 1px solid var(--border-subtle);
  }

  .family-select {
    height: 26px;
    min-width: 185px;
    padding: 0 22px 0 8px;
    border-radius: 4px;
    background-color: var(--bg-bar);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
    font-size: 12px;
    outline: none;
    flex-shrink: 0;
  }

  .group-hdr {
    flex-shrink: 0;
    display: flex;
    align-items: center;
    gap: 8px;
    margin-top: 6px;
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

  .icon-strip {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
    padding: 8px 0 14px;
    color: var(--text-secondary);
  }

  .icon-cell {
    width: 26px;
    height: 26px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    border-radius: 5px;
    background: var(--bg-hover);
  }

  /* Drawn by the Line pack because the selected pack has no such icon. */
  .icon-cell.fallback {
    opacity: 0.45;
  }

  .path {
    display: block;
    margin-top: 2px;
    font-family: var(--editor-font-family);
    font-size: 11px;
    word-break: break-all;
  }

  .folder-btn {
    flex-shrink: 0;
    height: 26px;
    padding: 0 10px;
    border-radius: 4px;
    border: 1px solid var(--border-strong);
    background: var(--bg-bar);
    color: var(--text-primary);
    font-size: 12px;
  }

  .folder-btn:hover {
    background: var(--bg-hover);
  }

  .problems {
    margin: 4px 0 12px;
    padding: 8px 10px;
    border-radius: 6px;
    border: 1px solid var(--red);
    background: color-mix(in srgb, var(--red) 10%, transparent);
    font-size: 12px;
    color: var(--text-primary);
  }

  .p-title {
    font-weight: 600;
    color: var(--red);
    margin-bottom: 4px;
  }

  .p-row {
    margin-top: 2px;
    word-break: break-word;
  }

  .p-file {
    font-family: var(--editor-font-family);
    font-weight: 600;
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
    cursor: var(--cursor-action);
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
    cursor: var(--cursor-action);
    flex-shrink: 0;
  }

  .swatch input {
    position: absolute;
    inset: 0;
    opacity: 0;
    cursor: var(--cursor-action);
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
    -webkit-user-select: text;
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
    -webkit-user-select: none;
    user-select: none;
  }
</style>
