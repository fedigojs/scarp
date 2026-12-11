import { StreamLanguage, type StreamParser } from "@codemirror/language";

// Syntax highlighting for .http / .rest request files (HTTP Client).
interface HttpState {
  section: "start" | "headers" | "body";
}

const METHOD_RE = /^(?:GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS|TRACE|CONNECT)\b/;

const parser: StreamParser<HttpState> = {
  name: "http",
  startState: () => ({ section: "start" }),
  copyState: (s) => ({ ...s }),
  blankLine(state) {
    if (state.section === "headers") state.section = "body";
  },
  token(stream, state) {
    if (stream.sol()) {
      if (stream.match(/^###.*/)) {
        state.section = "start";
        return "heading";
      }
      if (state.section !== "body" && stream.match(/^\s*(?:#|\/\/)\s*@\w[\w-]*/)) {
        return "meta";
      }
      if (state.section !== "body" && stream.match(/^\s*(?:#|\/\/).*/)) {
        return "comment";
      }
      if (state.section === "start") {
        if (stream.match(/^@[\w.-]+/)) return "variableName.definition";
        if (stream.match(METHOD_RE)) {
          state.section = "headers";
          return "keyword";
        }
        if (stream.match(/^https?:\/\//, false) || stream.match(/^\{\{/, false)) {
          state.section = "headers";
        }
      } else if (state.section === "headers") {
        if (stream.match(/^[A-Za-z0-9-]+(?=\s*:)/)) return "propertyName";
      } else if (state.section === "body") {
        if (stream.match(/^<\s+\S.*/)) return "link";
        if (stream.match(/^>\s*\{%.*/)) return "meta";
      }
    }
    if (stream.match(/^\{\{[^}]*\}\}/)) return "variableName.special";
    if (state.section === "body") {
      if (stream.match(/^"(?:[^"\\]|\\.)*"(?=\s*:)/)) return "propertyName";
      if (stream.match(/^"(?:[^"\\]|\\.)*"/)) return "string";
      if (stream.match(/^-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?/)) return "number";
      if (stream.match(/^(?:true|false|null)\b/)) return "atom";
    } else {
      if (stream.match(/^https?:\/\/[^\s{]+/)) return "link";
      if (stream.match(/^HTTP\/[\d.]+/)) return "keyword";
      if (stream.match(/^[?&][^=&\s{]+(?==)/)) return "attributeName";
    }
    stream.next();
    return null;
  },
  languageData: { commentTokens: { line: "#" } },
};

export const httpLanguage = StreamLanguage.define(parser);
