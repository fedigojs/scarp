import { EditorView } from "@codemirror/view";
import { HighlightStyle, syntaxHighlighting } from "@codemirror/language";
import { tags as t } from "@lezer/highlight";
import type { Extension } from "@codemirror/state";

const scarpEditorTheme = EditorView.theme(
  {
    "&": {
      color: "#dfe4f0",
      backgroundColor: "#111216",
      height: "100%",
      fontSize: "13.5px",
      fontFamily: "var(--font-mono)",
    },
    ".cm-scroller": {
      overflow: "auto",
      fontFamily: "var(--font-mono)",
      lineHeight: "1.6",
      fontVariantLigatures: "contextual",
    },
    ".cm-content": {
      caretColor: "#e09145",
      padding: "10px 0 40vh 0",
    },
    ".cm-cursor, .cm-dropCursor": {
      borderLeftColor: "#e09145",
      borderLeftWidth: "2px",
    },
    "&.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground, .cm-selectionBackground, .cm-content ::selection":
      {
        backgroundColor: "rgba(88, 148, 246, 0.28)",
      },
    ".cm-activeLine": {
      backgroundColor: "rgba(255, 255, 255, 0.032)",
    },
    ".cm-activeLineGutter": {
      backgroundColor: "rgba(255, 255, 255, 0.04)",
      color: "#c5cde0",
    },
    ".cm-gutters": {
      backgroundColor: "#111216",
      color: "#525b70",
      borderRight: "1px solid #1e212b",
      paddingRight: "6px",
      userSelect: "none",
    },
    ".cm-lineNumbers .cm-gutterElement": {
      padding: "0 10px 0 14px",
      minWidth: "42px",
    },
    ".cm-foldGutter .cm-gutterElement": {
      padding: "0 4px",
      color: "#525b70",
    },
    ".cm-foldPlaceholder": {
      backgroundColor: "#1e222d",
      border: "1px solid #2e3442",
      color: "#98a2b8",
      borderRadius: "4px",
      padding: "0 5px",
      margin: "0 4px",
    },
    ".cm-matchingBracket, .cm-nonmatchingBracket": {
      backgroundColor: "rgba(224, 145, 69, 0.2)",
      outline: "1px solid rgba(224, 145, 69, 0.45)",
      borderRadius: "2px",
    },
    ".cm-selectionMatch": {
      backgroundColor: "rgba(93, 194, 132, 0.16)",
      borderRadius: "2px",
    },
    ".cm-searchMatch": {
      backgroundColor: "rgba(229, 192, 123, 0.22)",
      outline: "1px solid rgba(229, 192, 123, 0.45)",
      borderRadius: "2px",
    },
    ".cm-searchMatch.cm-searchMatch-selected": {
      backgroundColor: "rgba(224, 145, 69, 0.36)",
    },
    ".cm-panels": {
      backgroundColor: "#16181e",
      color: "#dfe4f0",
      borderColor: "#222630",
    },
    ".cm-panels.cm-panels-top": {
      borderBottom: "1px solid #222630",
    },
    ".cm-panels.cm-panels-bottom": {
      borderTop: "1px solid #222630",
    },
    ".cm-panel.cm-search": {
      padding: "8px 12px",
      display: "flex",
      flexWrap: "wrap",
      alignItems: "center",
      gap: "6px",
      fontFamily: "var(--font-ui)",
      fontSize: "12.5px",
    },
    ".cm-panel.cm-search input, .cm-panel.cm-search button": {
      fontFamily: "var(--font-ui)",
      fontSize: "12px",
    },
    ".cm-textfield": {
      backgroundColor: "#111216",
      border: "1px solid #2e3442",
      borderRadius: "5px",
      color: "#e2e6f0",
      padding: "4px 8px",
      outline: "none",
    },
    ".cm-textfield:focus": {
      borderColor: "#e09145",
    },
    ".cm-button": {
      backgroundImage: "none",
      backgroundColor: "#212530",
      border: "1px solid #2e3442",
      borderRadius: "5px",
      color: "#dfe4f0",
      padding: "4px 9px",
      cursor: "pointer",
    },
    ".cm-button:hover": {
      backgroundColor: "#2b3040",
    },
    ".cm-tooltip": {
      border: "1px solid #2e3442",
      backgroundColor: "#181b23",
      color: "#e2e6f0",
      borderRadius: "6px",
      boxShadow: "0 10px 30px rgba(0, 0, 0, 0.45)",
    },
    ".cm-tooltip-autocomplete > ul > li[aria-selected]": {
      backgroundColor: "#252a38",
      color: "#ffffff",
    },
  },
  { dark: true }
);

const scarpHighlightStyle = HighlightStyle.define([
  { tag: [t.keyword, t.modifier, t.operatorKeyword], color: "#cf8ef4" },
  { tag: [t.controlKeyword, t.moduleKeyword], color: "#d592f7" },
  { tag: [t.name, t.deleted, t.character, t.macroName], color: "#dfe4f0" },
  { tag: [t.propertyName], color: "#80bfff" },
  { tag: [t.function(t.variableName), t.function(t.propertyName), t.labelName], color: "#6aa8ff" },
  { tag: [t.color, t.constant(t.name), t.standard(t.name)], color: "#e5a663" },
  { tag: [t.definition(t.name), t.separator], color: "#dfe4f0" },
  { tag: [t.typeName, t.className, t.changed, t.annotation, t.self, t.namespace], color: "#e5c07b" },
  { tag: [t.number, t.bool, t.null, t.atom], color: "#e09145" },
  { tag: [t.operator, t.url, t.escape, t.regexp, t.link, t.special(t.string)], color: "#5ec4d4" },
  { tag: [t.meta, t.comment], color: "#646e84", fontStyle: "italic" },
  { tag: t.strong, fontWeight: "bold" },
  { tag: t.emphasis, fontStyle: "italic" },
  { tag: t.strikethrough, textDecoration: "line-through" },
  { tag: t.link, color: "#6aa8ff", textDecoration: "underline" },
  { tag: t.heading, fontWeight: "bold", color: "#e09145" },
  { tag: [t.string, t.inserted], color: "#7cc88a" },
  { tag: t.invalid, color: "#f26d78" },
  { tag: t.tagName, color: "#e87a82" },
  { tag: t.attributeName, color: "#e5a663" },
  { tag: t.punctuation, color: "#8c96ad" },
]);

export const scarpTheme: Extension = [
  scarpEditorTheme,
  syntaxHighlighting(scarpHighlightStyle),
];
