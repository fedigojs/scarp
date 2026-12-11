import { type Extension } from "@codemirror/state";
import { StreamLanguage } from "@codemirror/language";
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
import { shell } from "@codemirror/legacy-modes/mode/shell";
import { dockerFile } from "@codemirror/legacy-modes/mode/dockerfile";
import { toml } from "@codemirror/legacy-modes/mode/toml";
import { nginx } from "@codemirror/legacy-modes/mode/nginx";
import { properties } from "@codemirror/legacy-modes/mode/properties";
import { diff } from "@codemirror/legacy-modes/mode/diff";
import { httpLanguage } from "./httpLanguage";

export interface LanguageMeta {
  label: string;
  color: string;
  lineComment?: string;
  extension: () => Extension[];
}

const REGISTRY: Record<string, LanguageMeta> = {
  go: {
    label: "Go",
    color: "#52b6d8",
    lineComment: "//",
    extension: () => [go()],
  },
  typescript: {
    label: "TypeScript",
    color: "#5b9bf8",
    lineComment: "//",
    extension: () => [javascript({ typescript: true })],
  },
  tsx: {
    label: "TSX",
    color: "#5b9bf8",
    lineComment: "//",
    extension: () => [javascript({ typescript: true, jsx: true })],
  },
  javascript: {
    label: "JavaScript",
    color: "#e5c07b",
    lineComment: "//",
    extension: () => [javascript()],
  },
  jsx: {
    label: "JSX",
    color: "#e5c07b",
    lineComment: "//",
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
  xml: {
    label: "XML",
    color: "#d18b62",
    extension: () => [html({ autoCloseTags: true })],
  },
  svg: {
    label: "SVG",
    color: "#e6a23c",
    extension: () => [html({ autoCloseTags: true })],
  },
  plantuml: {
    label: "PlantUML",
    color: "#b48ead",
    lineComment: "'",
    extension: () => [
      StreamLanguage.define({
        token(stream) {
          if (stream.eatSpace()) return null;
          if (stream.match(/^'.*/)) return "comment";
          if (stream.match(/^\/'[\s\S]*?'\//)) return "comment";
          if (stream.match(/^@(?:start|end)[a-zA-Z]+/)) return "keyword";
          if (stream.match(/^![a-zA-Z_]+/)) return "meta";
          if (stream.match(/^"([^"\\]|\\.)*"/)) return "string";
          if (stream.match(/^(?:<-->|<->|<--|<--|-->|->|\.\.>|\.\.>|<\.\.|<-|--|\.\.)/))
            return "operator";
          if (
            stream.match(
              /^(?:title|header|footer|caption|legend|endlegend|skinparam|actor|participant|boundary|control|entity|database|collections|queue|node|cloud|package|folder|frame|component|rectangle|artifact|storage|card|agent|file|stack|usecase|class|interface|abstract|enum|struct|state|object|note|end\s+note|as|if|then|elseif|else|endif|while|endwhile|repeat|fork|again|end\s+fork|start|stop|detach|return|activate|deactivate|autonumber|group|alt|opt|loop|par|break|critical|end|box|left|right|top|bottom|of|over|across|hide|show|scale|newpage)\b/i,
            )
          ) {
            return "keyword";
          }
          if (stream.match(/^#[0-9a-fA-F]{3,8}\b/)) return "atom";
          if (stream.match(/^\[[^\]]+\]/)) return "variableName";
          if (stream.match(/^[A-Za-z_][A-Za-z0-9_]*/)) return "variableName";
          stream.next();
          return null;
        },
      }),
    ],
  },
  mermaid: {
    label: "Mermaid",
    color: "#ff6b9d",
    lineComment: "%%",
    extension: () => [
      StreamLanguage.define({
        token(stream) {
          if (stream.eatSpace()) return null;
          if (stream.match(/^%%.*/)) return "comment";
          if (stream.match(/^"([^"\\]|\\.)*"/)) return "string";
          if (stream.match(/^(?:-->|==>|-.->|---|===|<-->)/)) return "operator";
          if (
            stream.match(
              /^(?:graph|flowchart|sequenceDiagram|classDiagram|stateDiagram|stateDiagram-v2|erDiagram|gantt|pie|mindmap|timeline|gitGraph|subgraph|end|participant|actor|Note|loop|alt|else|opt|par|and|rect|activate|deactivate|classDef|class|style|click|TB|TD|BT|RL|LR)\b/,
            )
          ) {
            return "keyword";
          }
          stream.next();
          return null;
        },
      }),
    ],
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
    lineComment: "#",
    extension: () => [python()],
  },
  rust: {
    label: "Rust",
    color: "#e09145",
    lineComment: "//",
    extension: () => [rust()],
  },
  yaml: {
    label: "YAML",
    color: "#c888d9",
    lineComment: "#",
    extension: () => [yaml()],
  },
  sql: {
    label: "SQL",
    color: "#5ec4d4",
    lineComment: "--",
    extension: () => [sql()],
  },
  shell: {
    label: "Shell",
    color: "#7cc88a",
    lineComment: "#",
    extension: () => [StreamLanguage.define(shell)],
  },
  toml: {
    label: "TOML",
    color: "#b38be0",
    lineComment: "#",
    extension: () => [StreamLanguage.define(toml)],
  },
  nginx: {
    label: "Nginx / Conf",
    color: "#4fb878",
    lineComment: "#",
    extension: () => [StreamLanguage.define(nginx)],
  },
  properties: {
    label: "Env / INI",
    color: "#d8ad5e",
    lineComment: "#",
    extension: () => [StreamLanguage.define(properties)],
  },
  makefile: {
    label: "Makefile",
    color: "#c2925b",
    lineComment: "#",
    extension: () => [StreamLanguage.define(shell)],
  },
  dockerfile: {
    label: "Dockerfile",
    color: "#4da6ff",
    lineComment: "#",
    extension: () => [StreamLanguage.define(dockerFile)],
  },
  diff: {
    label: "Diff / Patch",
    color: "#8ab4f8",
    extension: () => [StreamLanguage.define(diff)],
  },
  http: {
    label: "HTTP Request",
    color: "#e8a33d",
    lineComment: "#",
    extension: () => [httpLanguage],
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
  if (lower.endsWith(".html") || lower.endsWith(".xml") || lower.endsWith(".svg")) return "#e57c58";
  if (lower.endsWith(".md")) return "#9aa6c1";
  if (lower.endsWith(".yml") || lower.endsWith(".yaml")) return "#c888d9";
  if (lower.endsWith(".sql")) return "#5ec4d4";
  if (lower.endsWith(".http") || lower.endsWith(".rest")) return "#e8a33d";
  if (lower.endsWith(".sh") || lower.endsWith(".bash") || lower.endsWith(".zsh")) return "#7cc88a";
  if (lower === "dockerfile" || lower.startsWith("dockerfile.")) return "#4da6ff";
  if (lower.endsWith(".toml")) return "#b38be0";
  if (lower.endsWith(".conf") || lower === "nginx.conf") return "#4fb878";
  if (lower.startsWith(".env") || lower.endsWith(".ini") || lower.endsWith(".cfg"))
    return "#d8ad5e";
  return "#6b758d";
}
