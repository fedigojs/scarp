import type { Extension } from "@codemirror/state";
import { go } from "@codemirror/lang-go";
import { javascript } from "@codemirror/lang-javascript";
import { html } from "@codemirror/lang-html";
import { css } from "@codemirror/lang-css";
import { json } from "@codemirror/lang-json";
import { markdown } from "@codemirror/lang-markdown";
import { python } from "@codemirror/lang-python";
import { rust } from "@codemirror/lang-rust";
import { yaml } from "@codemirror/lang-yaml";
import { sql } from "@codemirror/lang-sql";

export interface LanguageMeta {
  label: string;
  color: string;
  extension: () => Extension[];
}

const REGISTRY: Record<string, LanguageMeta> = {
  go: {
    label: "Go",
    color: "#52b6d8",
    extension: () => [go()],
  },
  typescript: {
    label: "TypeScript",
    color: "#5b9bf8",
    extension: () => [javascript({ typescript: true })],
  },
  tsx: {
    label: "TSX",
    color: "#5b9bf8",
    extension: () => [javascript({ typescript: true, jsx: true })],
  },
  javascript: {
    label: "JavaScript",
    color: "#e5c07b",
    extension: () => [javascript()],
  },
  jsx: {
    label: "JSX",
    color: "#e5c07b",
    extension: () => [javascript({ jsx: true })],
  },
  svelte: {
    label: "Svelte",
    color: "#ff6633",
    extension: () => [html({ autoCloseTags: true })],
  },
  html: {
    label: "HTML",
    color: "#e57c58",
    extension: () => [html({ autoCloseTags: true })],
  },
  css: {
    label: "CSS",
    color: "#6fb6ff",
    extension: () => [css()],
  },
  json: {
    label: "JSON",
    color: "#d4b36a",
    extension: () => [json()],
  },
  markdown: {
    label: "Markdown",
    color: "#9aa6c1",
    extension: () => [markdown()],
  },
  python: {
    label: "Python",
    color: "#63b36e",
    extension: () => [python()],
  },
  rust: {
    label: "Rust",
    color: "#e09145",
    extension: () => [rust()],
  },
  yaml: {
    label: "YAML",
    color: "#c888d9",
    extension: () => [yaml()],
  },
  sql: {
    label: "SQL",
    color: "#5ec4d4",
    extension: () => [sql()],
  },
  shell: {
    label: "Shell",
    color: "#7cc88a",
    extension: () => [],
  },
  toml: {
    label: "TOML",
    color: "#b38be0",
    extension: () => [],
  },
  makefile: {
    label: "Makefile",
    color: "#c2925b",
    extension: () => [],
  },
  dockerfile: {
    label: "Dockerfile",
    color: "#4da6ff",
    extension: () => [],
  },
  plaintext: {
    label: "Plain Text",
    color: "#768199",
    extension: () => [],
  },
};

export function getLanguageMeta(lang: string): LanguageMeta {
  return REGISTRY[lang] ?? REGISTRY.plaintext;
}

export function getLanguageExtension(lang: string): Extension[] {
  return getLanguageMeta(lang).extension();
}

export function getFileBadgeColor(fileName: string): string {
  const lower = fileName.toLowerCase();
  if (lower.endsWith(".go") || lower === "go.mod" || lower === "go.sum") return "#52b6d8";
  if (lower.endsWith(".ts") || lower.endsWith(".tsx")) return "#5b9bf8";
  if (lower.endsWith(".js") || lower.endsWith(".jsx")) return "#e5c07b";
  if (lower.endsWith(".svelte")) return "#ff6633";
  if (lower.endsWith(".rs")) return "#e09145";
  if (lower.endsWith(".py")) return "#63b36e";
  if (lower.endsWith(".json")) return "#d4b36a";
  if (lower.endsWith(".css") || lower.endsWith(".scss")) return "#6fb6ff";
  if (lower.endsWith(".html")) return "#e57c58";
  if (lower.endsWith(".md")) return "#9aa6c1";
  if (lower.endsWith(".yml") || lower.endsWith(".yaml")) return "#c888d9";
  if (lower.endsWith(".sql")) return "#5ec4d4";
  return "#6b758d";
}
