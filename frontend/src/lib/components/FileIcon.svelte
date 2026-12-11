<script lang="ts">
  interface Props {
    name: string;
    isDir?: boolean;
    open?: boolean;
    size?: number;
  }

  let { name, isDir = false, open = false, size = 15 }: Props = $props();

  let lower = $derived(name.toLowerCase());

  let ext = $derived.by(() => {
    const base = lower.includes("/") ? lower.slice(lower.lastIndexOf("/") + 1) : lower;
    const idx = base.lastIndexOf(".");
    return idx > 0 ? base.slice(idx + 1) : "";
  });

  let baseName = $derived(lower.includes("/") ? lower.slice(lower.lastIndexOf("/") + 1) : lower);

  type FolderTone = "default" | "source" | "test" | "docs" | "assets" | "muted" | "config";

  let folderTone = $derived.by<FolderTone>(() => {
    if (!isDir) return "default";
    if (
      [
        "src",
        "lib",
        "internal",
        "pkg",
        "cmd",
        "app",
        "core",
        "modules",
        "components",
        "frontend",
        "backend",
      ].includes(baseName)
    ) {
      return "source";
    }
    if (["test", "tests", "__tests__", "spec", "specs", "e2e"].includes(baseName)) {
      return "test";
    }
    if (["doc", "docs", "documentation"].includes(baseName)) {
      return "docs";
    }
    if (
      ["assets", "static", "public", "images", "img", "icons", "media", "fonts"].includes(baseName)
    ) {
      return "assets";
    }
    if (
      [
        "node_modules",
        "bin",
        "dist",
        "build",
        "out",
        "target",
        ".git",
        ".idea",
        ".task",
        "__pycache__",
        ".venv",
        "venv",
      ].includes(baseName)
    ) {
      return "muted";
    }
    if (baseName.startsWith(".") || baseName.startsWith("_")) {
      return "config";
    }
    return "default";
  });

  function folderColors(tone: FolderTone): { stroke: string; fill: string } {
    switch (tone) {
      case "source":
        return { stroke: "#5c9cf5", fill: "rgba(92, 156, 245, 0.22)" };
      case "test":
        return { stroke: "#5cb87a", fill: "rgba(92, 184, 122, 0.2)" };
      case "docs":
        return { stroke: "#56bfd0", fill: "rgba(86, 191, 208, 0.2)" };
      case "assets":
        return { stroke: "#b38cf5", fill: "rgba(179, 140, 245, 0.2)" };
      case "config":
        return { stroke: "#c99559", fill: "rgba(201, 149, 89, 0.18)" };
      case "muted":
        return { stroke: "#6c7382", fill: "rgba(108, 115, 130, 0.14)" };
      default:
        return { stroke: "#8f99ad", fill: "rgba(143, 153, 173, 0.2)" };
    }
  }

  type FileKind =
    | "go"
    | "python"
    | "ts"
    | "tsx"
    | "js"
    | "jsx"
    | "svelte"
    | "html"
    | "css"
    | "scss"
    | "json"
    | "yaml"
    | "toml"
    | "md"
    | "shell"
    | "docker"
    | "git"
    | "sql"
    | "rust"
    | "c"
    | "cpp"
    | "java"
    | "kotlin"
    | "xml"
    | "svg"
    | "diagram"
    | "pdf"
    | "image"
    | "lock"
    | "env"
    | "text";

  let fileKind = $derived.by<FileKind>(() => {
    if (
      baseName === "dockerfile" ||
      baseName.startsWith("dockerfile.") ||
      baseName.startsWith("docker-compose") ||
      baseName === ".dockerignore"
    ) {
      return "docker";
    }
    if (baseName === ".gitignore" || baseName === ".gitattributes" || baseName === ".gitmodules") {
      return "git";
    }
    if (baseName === "go.mod" || baseName === "go.sum") {
      return "go";
    }
    if (baseName === "makefile" || baseName === "justfile" || baseName === "procfile") {
      return "shell";
    }
    if (baseName === "taskfile.yml" || baseName === "taskfile.yaml") {
      return "yaml";
    }
    if (baseName.startsWith(".env")) {
      return "env";
    }
    if (
      baseName.endsWith(".lock") ||
      baseName === "package-lock.json" ||
      baseName === "pnpm-lock.yaml" ||
      baseName === "yarn.lock"
    ) {
      return "lock";
    }
    switch (ext) {
      case "go":
        return "go";
      case "py":
      case "pyi":
      case "pyw":
      case "ipynb":
        return "python";
      case "ts":
      case "mts":
      case "cts":
        return "ts";
      case "tsx":
        return "tsx";
      case "js":
      case "mjs":
      case "cjs":
        return "js";
      case "jsx":
        return "jsx";
      case "svelte":
        return "svelte";
      case "html":
      case "htm":
        return "html";
      case "css":
        return "css";
      case "scss":
      case "sass":
      case "less":
        return "scss";
      case "json":
      case "jsonc":
      case "json5":
        return "json";
      case "yml":
      case "yaml":
        return "yaml";
      case "toml":
      case "ini":
      case "cfg":
      case "conf":
      case "properties":
        return "toml";
      case "md":
      case "mdx":
      case "markdown":
      case "rst":
        return "md";
      case "sh":
      case "bash":
      case "zsh":
      case "fish":
        return "shell";
      case "sql":
      case "sqlite":
      case "db":
        return "sql";
      case "rs":
        return "rust";
      case "c":
      case "h":
        return "c";
      case "cpp":
      case "cc":
      case "cxx":
      case "hpp":
      case "hh":
        return "cpp";
      case "java":
        return "java";
      case "kt":
      case "kts":
        return "kotlin";
      case "xml":
      case "plist":
      case "xaml":
        return "xml";
      case "svg":
        return "svg";
      case "puml":
      case "plantuml":
      case "pu":
      case "iuml":
      case "wsd":
      case "dot":
      case "gv":
      case "mmd":
      case "mermaid":
        return "diagram";
      case "pdf":
        return "pdf";
      case "png":
      case "jpg":
      case "jpeg":
      case "gif":
      case "webp":
      case "ico":
      case "icns":
      case "bmp":
      case "avif":
      case "tif":
      case "tiff":
        return "image";
      default:
        return "text";
    }
  });
</script>

<span class="file-icon" style:width={`${size}px`} style:height={`${size}px`} aria-hidden="true">
  {#if isDir}
    {@const fc = folderColors(folderTone)}
    {#if open}
      <svg viewBox="0 0 16 16" width={size} height={size} fill="none">
        <path
          d="M1.6 4.2a1.1 1.1 0 0 1 1.1-1.1h3.05l1.3 1.4h6.25a1.1 1.1 0 0 1 1.1 1.1v1.2H3.45a1 1 0 0 0-.96.73L1.6 10.7V4.2Z"
          fill={fc.fill}
          stroke={fc.stroke}
          stroke-width="1.15"
          stroke-linejoin="round"
        />
        <path
          d="M1.8 12.6a.95.95 0 0 0 .92.7h10.22a1 1 0 0 0 .96-.72l1.2-4.65a.85.85 0 0 0-.82-1.08H3.8a1 1 0 0 0-.96.73L1.8 12.6Z"
          fill={fc.fill}
          stroke={fc.stroke}
          stroke-width="1.15"
          stroke-linejoin="round"
        />
      </svg>
    {:else}
      <svg viewBox="0 0 16 16" width={size} height={size} fill="none">
        <path
          d="M1.6 4.1a1.1 1.1 0 0 1 1.1-1.1h3.05l1.3 1.4h6.25a1.1 1.1 0 0 1 1.1 1.1v6.4a1.1 1.1 0 0 1-1.1 1.1H2.7a1.1 1.1 0 0 1-1.1-1.1V4.1Z"
          fill={fc.fill}
          stroke={fc.stroke}
          stroke-width="1.2"
          stroke-linejoin="round"
        />
      </svg>
    {/if}
  {:else if fileKind === "go"}
    <svg viewBox="0 0 16 16" width={size} height={size} fill="none">
      <rect
        x="1.5"
        y="3.2"
        width="13"
        height="9.6"
        rx="2.2"
        fill="rgba(77, 196, 214, 0.16)"
        stroke="#4dc4d6"
        stroke-width="1.15"
      />
      <text
        x="8"
        y="10.4"
        text-anchor="middle"
        fill="#63d8ea"
        font-size="6.8"
        font-weight="700"
        font-family="ui-monospace, SFMono-Regular, monospace"
      >
        GO
      </text>
    </svg>
  {:else if fileKind === "python"}
    <svg viewBox="0 0 16 16" width={size} height={size} fill="none">
      <path
        d="M7.9 2C5.7 2 5.9 3 5.9 3v1.6h3.2v.6H4.6S2.5 5 2.5 7.4s1.8 2.3 1.8 2.3h1.1V8.4s-.06-1.8 1.8-1.8h3s1.6.03 1.6-1.6V3.4S12.1 2 7.9 2Z"
        fill="#4b8bbe"
      />
      <circle cx="6.7" cy="3.4" r="0.65" fill="#181a1f" />
      <path
        d="M8.1 14c2.2 0 2-1 2-1v-1.6H6.9v-.6h4.5s2.1.2 2.1-2.2-1.8-2.3-1.8-2.3h-1.1v1.3s.06 1.8-1.8 1.8h-3s-1.6-.03-1.6 1.6v1.6S3.9 14 8.1 14Z"
        fill="#f0c84b"
      />
      <circle cx="9.3" cy="12.6" r="0.65" fill="#181a1f" />
    </svg>
  {:else if fileKind === "ts"}
    <svg viewBox="0 0 16 16" width={size} height={size} fill="none">
      <rect
        x="1.8"
        y="1.8"
        width="12.4"
        height="12.4"
        rx="2"
        fill="rgba(69, 145, 240, 0.2)"
        stroke="#4c96f2"
        stroke-width="1.15"
      />
      <text
        x="8"
        y="10.7"
        text-anchor="middle"
        fill="#73b1ff"
        font-size="7"
        font-weight="700"
        font-family="system-ui, sans-serif"
      >
        TS
      </text>
    </svg>
  {:else if fileKind === "tsx" || fileKind === "jsx"}
    <svg viewBox="0 0 16 16" width={size} height={size} fill="none">
      <circle cx="8" cy="8" r="1.45" fill={fileKind === "tsx" ? "#58c4dc" : "#f0cf5d"} />
      <ellipse
        cx="8"
        cy="8"
        rx="6.1"
        ry="2.4"
        stroke={fileKind === "tsx" ? "#58c4dc" : "#f0cf5d"}
        stroke-width="1.05"
      />
      <ellipse
        cx="8"
        cy="8"
        rx="6.1"
        ry="2.4"
        transform="rotate(60 8 8)"
        stroke={fileKind === "tsx" ? "#58c4dc" : "#f0cf5d"}
        stroke-width="1.05"
      />
      <ellipse
        cx="8"
        cy="8"
        rx="6.1"
        ry="2.4"
        transform="rotate(120 8 8)"
        stroke={fileKind === "tsx" ? "#58c4dc" : "#f0cf5d"}
        stroke-width="1.05"
      />
    </svg>
  {:else if fileKind === "js"}
    <svg viewBox="0 0 16 16" width={size} height={size} fill="none">
      <rect
        x="1.8"
        y="1.8"
        width="12.4"
        height="12.4"
        rx="2"
        fill="rgba(240, 207, 93, 0.18)"
        stroke="#e5c054"
        stroke-width="1.15"
      />
      <text
        x="8"
        y="10.7"
        text-anchor="middle"
        fill="#f3d46b"
        font-size="7"
        font-weight="700"
        font-family="system-ui, sans-serif"
      >
        JS
      </text>
    </svg>
  {:else if fileKind === "svelte"}
    <svg viewBox="0 0 16 16" width={size} height={size} fill="none">
      <path
        d="M11.7 3.1c-1.2-1.4-3.3-1.6-4.8-.6L4.2 4.2C3 5 2.5 6.4 3 7.7c.2.6.6 1.1 1.1 1.4-.3.6-.3 1.3-.1 2 .5 1.4 2 2.2 3.5 1.9l2.7-1.7c1.2-.8 1.7-2.2 1.2-3.5-.2-.6-.6-1.1-1.1-1.4.3-.6.3-1.3.1-2-.2-.5-.4-.9-.7-1.3Z"
        fill="rgba(255, 90, 44, 0.2)"
        stroke="#ff6238"
        stroke-width="1.2"
      />
      <path
        d="M6.4 9.7c.7.5 1.7.5 2.4 0l1.4-.9M9.6 6.3c-.7-.5-1.7-.5-2.4 0l-1.4.9"
        stroke="#ff7c57"
        stroke-width="1.15"
        stroke-linecap="round"
      />
    </svg>
  {:else if fileKind === "html"}
    <svg viewBox="0 0 16 16" width={size} height={size} fill="none">
      <path
        d="M5.4 4.6 2 8l3.4 3.4M10.6 4.6 14 8l-3.4 3.4M9.1 3.6 6.9 12.4"
        stroke="#e47247"
        stroke-width="1.35"
        stroke-linecap="round"
        stroke-linejoin="round"
      />
    </svg>
  {:else if fileKind === "css" || fileKind === "scss"}
    <svg viewBox="0 0 16 16" width={size} height={size} fill="none">
      <path
        d="M5.7 2.8 4.4 13.2M11.6 2.8 10.3 13.2M2.8 6h10.8M2.4 10h10.8"
        stroke={fileKind === "scss" ? "#d96ea6" : "#5ea8fa"}
        stroke-width="1.35"
        stroke-linecap="round"
      />
    </svg>
  {:else if fileKind === "json"}
    <svg viewBox="0 0 16 16" width={size} height={size} fill="none">
      <path
        d="M5.6 2.8C4.3 2.8 4 3.6 4 4.6v1.8c0 .8-.5 1.3-1.2 1.6.7.3 1.2.8 1.2 1.6v1.8c0 1 .3 1.8 1.6 1.8"
        stroke="#e5c07b"
        stroke-width="1.35"
        stroke-linecap="round"
      />
      <path
        d="M10.4 2.8c1.3 0 1.6.8 1.6 1.8v1.8c0 .8.5 1.3 1.2 1.6-.7.3-1.2.8-1.2 1.6v1.8c0 1-.3 1.8-1.6 1.8"
        stroke="#e5c07b"
        stroke-width="1.35"
        stroke-linecap="round"
      />
    </svg>
  {:else if fileKind === "yaml"}
    <svg viewBox="0 0 16 16" width={size} height={size} fill="none">
      <path
        d="M3 4h2.5M7.5 4H13M4.8 8h2.2M9 8h4M4.8 12h2.2M9 12h3"
        stroke="#df6d7c"
        stroke-width="1.35"
        stroke-linecap="round"
      />
      <circle cx="3" cy="8" r="0.9" fill="#df6d7c" />
      <circle cx="3" cy="12" r="0.9" fill="#df6d7c" />
    </svg>
  {:else if fileKind === "toml" || fileKind === "env"}
    <svg viewBox="0 0 16 16" width={size} height={size} fill="none">
      <circle
        cx="8"
        cy="8"
        r="2.3"
        stroke={fileKind === "env" ? "#e5c07b" : "#97a2b5"}
        stroke-width="1.25"
      />
      <path
        d="M8 2.2v1.6M8 12.2v1.6M2.2 8h1.6M12.2 8h1.6M3.9 3.9l1.1 1.1M11 11l1.1 1.1M12.1 3.9 11 5M5 11l-1.1 1.1"
        stroke={fileKind === "env" ? "#e5c07b" : "#97a2b5"}
        stroke-width="1.25"
        stroke-linecap="round"
      />
    </svg>
  {:else if fileKind === "md"}
    <svg viewBox="0 0 16 16" width={size} height={size} fill="none">
      <rect
        x="1.6"
        y="3"
        width="12.8"
        height="10"
        rx="1.6"
        fill="rgba(108, 182, 255, 0.14)"
        stroke="#6cb6ff"
        stroke-width="1.15"
      />
      <path
        d="M3.8 10.4V5.6l2.1 2.4 2.1-2.4v4.8M11.3 5.7v4.3m0 0-1.4-1.5m1.4 1.5 1.4-1.5"
        stroke="#89c4ff"
        stroke-width="1.2"
        stroke-linecap="round"
        stroke-linejoin="round"
      />
    </svg>
  {:else if fileKind === "shell"}
    <svg viewBox="0 0 16 16" width={size} height={size} fill="none">
      <rect
        x="1.8"
        y="2.6"
        width="12.4"
        height="10.8"
        rx="1.8"
        fill="rgba(98, 194, 134, 0.14)"
        stroke="#62c286"
        stroke-width="1.15"
      />
      <path
        d="M4.4 6 6.7 8 4.4 10M7.8 10h3.6"
        stroke="#78d69a"
        stroke-width="1.3"
        stroke-linecap="round"
        stroke-linejoin="round"
      />
    </svg>
  {:else if fileKind === "docker"}
    <svg viewBox="0 0 16 16" width={size} height={size} fill="none">
      <rect x="3.2" y="5.6" width="2.1" height="1.8" rx="0.3" fill="#55acf7" />
      <rect x="5.9" y="5.6" width="2.1" height="1.8" rx="0.3" fill="#55acf7" />
      <rect x="8.6" y="5.6" width="2.1" height="1.8" rx="0.3" fill="#55acf7" />
      <rect x="5.9" y="3.3" width="2.1" height="1.8" rx="0.3" fill="#55acf7" />
      <path
        d="M1.8 8.3h10.8c.4-.8 1.2-1.1 1.9-.9-.2 1.2-.8 2.1-1.6 2.6-.9 2-3 3.1-5.8 3.1-3.3 0-5.3-1.8-5.3-4.8Z"
        fill="rgba(85, 172, 247, 0.22)"
        stroke="#55acf7"
        stroke-width="1.1"
        stroke-linejoin="round"
      />
    </svg>
  {:else if fileKind === "git"}
    <svg viewBox="0 0 16 16" width={size} height={size} fill="none">
      <rect
        x="3.5"
        y="3.5"
        width="9"
        height="9"
        rx="1.4"
        transform="rotate(45 8 8)"
        fill="rgba(228, 103, 71, 0.18)"
        stroke="#e46747"
        stroke-width="1.15"
      />
      <circle cx="8" cy="5.6" r="1" fill="#f08365" />
      <circle cx="8" cy="10.4" r="1" fill="#f08365" />
      <path d="M8 6.6v2.8" stroke="#f08365" stroke-width="1.1" />
    </svg>
  {:else if fileKind === "sql"}
    <svg viewBox="0 0 16 16" width={size} height={size} fill="none">
      <ellipse
        cx="8"
        cy="4.2"
        rx="4.8"
        ry="1.8"
        fill="rgba(217, 155, 82, 0.2)"
        stroke="#d99b52"
        stroke-width="1.15"
      />
      <path
        d="M3.2 4.2v7.6c0 1 2.15 1.8 4.8 1.8s4.8-.8 4.8-1.8V4.2"
        stroke="#d99b52"
        stroke-width="1.15"
      />
      <path d="M3.2 8c0 1 2.15 1.8 4.8 1.8s4.8-.8 4.8-1.8" stroke="#d99b52" stroke-width="1.05" />
    </svg>
  {:else if fileKind === "rust"}
    <svg viewBox="0 0 16 16" width={size} height={size} fill="none">
      <circle
        cx="8"
        cy="8"
        r="5.5"
        fill="rgba(222, 122, 75, 0.16)"
        stroke="#de7a4b"
        stroke-width="1.2"
      />
      <text
        x="8"
        y="10.5"
        text-anchor="middle"
        fill="#ee9164"
        font-size="6.8"
        font-weight="700"
        font-family="ui-monospace, monospace"
      >
        RS
      </text>
    </svg>
  {:else if fileKind === "c" || fileKind === "cpp"}
    <svg viewBox="0 0 16 16" width={size} height={size} fill="none">
      <rect
        x="1.8"
        y="2.2"
        width="12.4"
        height="11.6"
        rx="2"
        fill="rgba(91, 155, 213, 0.16)"
        stroke="#5b9bd5"
        stroke-width="1.15"
      />
      <text
        x="8"
        y="10.4"
        text-anchor="middle"
        fill="#7bb8f0"
        font-size="6.5"
        font-weight="700"
        font-family="system-ui, sans-serif"
      >
        {fileKind === "cpp" ? "C+" : "C"}
      </text>
    </svg>
  {:else if fileKind === "java" || fileKind === "kotlin"}
    <svg viewBox="0 0 16 16" width={size} height={size} fill="none">
      <rect
        x="1.8"
        y="2.2"
        width="12.4"
        height="11.6"
        rx="2"
        fill={fileKind === "kotlin" ? "rgba(156, 124, 244, 0.18)" : "rgba(224, 122, 82, 0.18)"}
        stroke={fileKind === "kotlin" ? "#9c7cf4" : "#e07a52"}
        stroke-width="1.15"
      />
      <text
        x="8"
        y="10.4"
        text-anchor="middle"
        fill={fileKind === "kotlin" ? "#b79cf8" : "#f09673"}
        font-size="6.8"
        font-weight="700"
        font-family="system-ui, sans-serif"
      >
        {fileKind === "kotlin" ? "KT" : "JV"}
      </text>
    </svg>
  {:else if fileKind === "xml" || fileKind === "svg"}
    <svg viewBox="0 0 16 16" width={size} height={size} fill="none">
      <path
        d="M5.4 4.6 2 8l3.4 3.4M10.6 4.6 14 8l-3.4 3.4"
        stroke={fileKind === "svg" ? "#e5b856" : "#d98b4f"}
        stroke-width="1.35"
        stroke-linecap="round"
        stroke-linejoin="round"
      />
      <circle cx="8" cy="8" r="1.2" fill={fileKind === "svg" ? "#e5b856" : "#d98b4f"} />
    </svg>
  {:else if fileKind === "diagram"}
    <svg viewBox="0 0 16 16" width={size} height={size} fill="none">
      <rect
        x="2"
        y="2.2"
        width="5"
        height="3.6"
        rx="1"
        fill="rgba(180, 142, 173, 0.2)"
        stroke="#c792ea"
        stroke-width="1.15"
      />
      <rect
        x="9"
        y="10.2"
        width="5"
        height="3.6"
        rx="1"
        fill="rgba(130, 170, 255, 0.2)"
        stroke="#82aaff"
        stroke-width="1.15"
      />
      <path
        d="M7 4h3.5v4.5M10.5 8.5 9 7m1.5 1.5L12 7"
        stroke="#c792ea"
        stroke-width="1.15"
        stroke-linecap="round"
        stroke-linejoin="round"
      />
    </svg>
  {:else if fileKind === "pdf"}
    <svg viewBox="0 0 16 16" width={size} height={size} fill="none">
      <rect
        x="1.8"
        y="2.2"
        width="12.4"
        height="11.6"
        rx="2"
        fill="rgba(224, 108, 117, 0.18)"
        stroke="#e06c75"
        stroke-width="1.15"
      />
      <text
        x="8"
        y="10.3"
        text-anchor="middle"
        fill="#f08a93"
        font-size="5.6"
        font-weight="700"
        font-family="system-ui, sans-serif"
      >
        PDF
      </text>
    </svg>
  {:else if fileKind === "image"}
    <svg viewBox="0 0 16 16" width={size} height={size} fill="none">
      <rect
        x="2"
        y="2.5"
        width="12"
        height="11"
        rx="1.6"
        fill="rgba(180, 142, 173, 0.16)"
        stroke="#b48ead"
        stroke-width="1.15"
      />
      <circle cx="5.4" cy="5.8" r="1.1" fill="#d8b4d2" />
      <path
        d="M3 11.8 6.4 8.2l2.4 2.4 1.7-1.7 2.5 2.9"
        stroke="#c89ec2"
        stroke-width="1.15"
        stroke-linecap="round"
        stroke-linejoin="round"
      />
    </svg>
  {:else if fileKind === "lock"}
    <svg viewBox="0 0 16 16" width={size} height={size} fill="none">
      <rect
        x="3.5"
        y="7.2"
        width="9"
        height="6.3"
        rx="1.3"
        fill="rgba(139, 148, 165, 0.18)"
        stroke="#8b94a5"
        stroke-width="1.15"
      />
      <path
        d="M5.5 7.2V5.3a2.5 2.5 0 0 1 5 0v1.9"
        stroke="#8b94a5"
        stroke-width="1.2"
        stroke-linecap="round"
      />
    </svg>
  {:else}
    <svg viewBox="0 0 16 16" width={size} height={size} fill="none">
      <path
        d="M3.5 2.2h5.7l3.3 3.3v8.3a1 1 0 0 1-1 1h-8a1 1 0 0 1-1-1V3.2a1 1 0 0 1 1-1Z"
        fill="rgba(139, 148, 165, 0.1)"
        stroke="#8b94a5"
        stroke-width="1.15"
        stroke-linejoin="round"
      />
      <path d="M9 2.3v3.3h3.3" stroke="#8b94a5" stroke-width="1.1" stroke-linejoin="round" />
      <path d="M5.5 8.5h5M5.5 11h3.4" stroke="#7c8596" stroke-width="1.1" stroke-linecap="round" />
    </svg>
  {/if}
</span>

<style>
  .file-icon {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex-shrink: 0;
  }
</style>
