import { EditorView } from "@codemirror/view";
import { HighlightStyle, syntaxHighlighting } from "@codemirror/language";
import { tags as t } from "@lezer/highlight";
import type { Extension } from "@codemirror/state";

const scarpEditorTheme = EditorView.theme(
  {
    "&": {
      color: "#d8dde8",
      backgroundColor: "#0e1013",
      height: "100%",
      fontSize: "13px",
      fontFamily: "var(--font-mono)",
    },
    ".cm-scroller": {
      overflow: "auto",
      fontFamily: "var(--font-mono)",
      lineHeight: "1.58",
      fontVariantLigatures: "contextual",
    },
    ".cm-content": {
      caretColor: "#4e8ef7",
      padding: "8px 0 36vh 0",
    },
    ".cm-cursor, .cm-dropCursor": {
      borderLeftColor: "#4e8ef7",
      borderLeftWidth: "2px",
    },
    "&.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground, .cm-selectionBackground, .cm-content ::selection":
      {
        backgroundColor: "rgba(78, 142, 247, 0.26)",
      },
    ".cm-activeLine": {
      backgroundColor: "rgba(255, 255, 255, 0.026)",
    },
    ".cm-activeLineGutter": {
      backgroundColor: "rgba(255, 255, 255, 0.035)",
      color: "#bcc4d6",
    },
    ".cm-gutters": {
      backgroundColor: "#0e1013",
      color: "#4a5264",
      borderRight: "1px solid #1b1f27",
      paddingRight: "6px",
      userSelect: "none",
    },
    ".cm-lineNumbers .cm-gutterElement": {
      padding: "0 10px 0 12px",
      minWidth: "40px",
    },
    ".cm-foldGutter .cm-gutterElement": {
      padding: "0 3px",
      color: "#4a5264",
    },
    ".cm-foldPlaceholder": {
      backgroundColor: "#1b1f27",
      border: "1px solid #2b313e",
      color: "#929bad",
      borderRadius: "2px",
      padding: "0 4px",
      margin: "0 4px",
    },
    ".cm-matchingBracket, .cm-nonmatchingBracket": {
      backgroundColor: "rgba(78, 142, 247, 0.2)",
      outline: "1px solid rgba(78, 142, 247, 0.45)",
      borderRadius: "1px",
    },
    ".cm-selectionMatch": {
      backgroundColor: "rgba(79, 184, 120, 0.15)",
    },
    ".cm-searchMatch": {
      backgroundColor: "rgba(216, 173, 94, 0.22)",
      outline: "1px solid rgba(216, 173, 94, 0.45)",
    },
    ".cm-searchMatch.cm-searchMatch-selected": {
      backgroundColor: "rgba(78, 142, 247, 0.35)",
    },
    ".cm-panels": {
      backgroundColor: "#14161a",
      color: "#d8dde8",
      borderColor: "#21252d",
    },
    ".cm-panels.cm-panels-top": {
      borderBottom: "1px solid #21252d",
    },
    ".cm-panels.cm-panels-bottom": {
      borderTop: "1px solid #21252d",
    },
    ".cm-panel.cm-search": {
      padding: "6px 10px",
      display: "flex",
      flexWrap: "wrap",
      alignItems: "center",
      gap: "6px",
      fontFamily: "var(--font-ui)",
      fontSize: "12px",
      backgroundColor: "#181b21",
    },
    ".cm-panel.cm-search label": {
      display: "inline-flex",
      alignItems: "center",
      gap: "4px",
      color: "#9aa6c1",
      fontSize: "11px",
      cursor: "pointer",
    },
    ".cm-panel.cm-search button[name='close']": {
      color: "#838c9e",
      fontSize: "15px",
      lineHeight: "1",
      padding: "2px 6px",
      borderRadius: "3px",
      backgroundColor: "transparent",
      border: "none",
      cursor: "pointer",
    },
    ".cm-panel.cm-search button[name='close']:hover": {
      backgroundColor: "rgba(255, 255, 255, 0.08)",
      color: "#edf1f8",
    },
    ".cm-textfield": {
      backgroundColor: "#0e1013",
      border: "1px solid #303644",
      borderRadius: "3px",
      color: "#d8dde8",
      padding: "3px 7px",
      outline: "none",
      fontFamily: "var(--font-mono)",
      fontSize: "11.5px",
    },
    ".cm-textfield:focus": {
      borderColor: "#4e8ef7",
    },
    ".cm-button": {
      backgroundImage: "none",
      backgroundColor: "#222630",
      border: "1px solid #353c4c",
      borderRadius: "3px",
      color: "#d8dde8",
      padding: "2px 8px",
      fontSize: "11px",
      cursor: "pointer",
    },
    ".cm-button:hover": {
      backgroundColor: "#2d3340",
    },
    /* Subtle vertical indent guides for Python / YAML / Go / TS */
    ".cm-line.cm-scarp-ig": {
      backgroundImage:
        "repeating-linear-gradient(to right, rgba(255, 255, 255, 0.065) 0 1px, transparent 1px var(--ig-step, 2ch))",
      backgroundSize: "var(--ig-width, 0ch) 100%",
      backgroundPosition: "6px 0",
      backgroundRepeat: "no-repeat",
    },
    /* Dark autocomplete popup in PyCharm style */
    ".cm-tooltip": {
      backgroundColor: "#1d2027",
      border: "1px solid #343b4a",
      borderRadius: "5px",
      boxShadow: "0 12px 32px rgba(0, 0, 0, 0.55)",
      color: "#d8dde8",
    },
    ".cm-tooltip.cm-tooltip-autocomplete > ul": {
      fontFamily: "var(--font-mono)",
      fontSize: "11.5px",
      maxHeight: "260px",
    },
    ".cm-tooltip.cm-tooltip-autocomplete > ul > li": {
      padding: "3px 8px",
      display: "flex",
      alignItems: "center",
      justifyContent: "space-between",
      gap: "12px",
    },
    ".cm-tooltip.cm-tooltip-autocomplete > ul > li[aria-selected]": {
      backgroundColor: "#2b4269",
      color: "#ffffff",
    },
    ".cm-completionDetail": {
      color: "#838c9e",
      fontStyle: "normal",
      fontSize: "10.5px",
    },
    /* MergeView / Side-by-side Diff styling */
    ".cm-mergeView": {
      height: "100%",
    },
    ".cm-mergeViewEditors": {
      height: "100%",
    },
    ".cm-mergeViewEditor": {
      height: "100%",
      overflow: "hidden",
    },
    ".cm-merge-a .cm-changedLine": {
      backgroundColor: "rgba(222, 93, 104, 0.13)",
    },
    ".cm-merge-b .cm-changedLine": {
      backgroundColor: "rgba(79, 184, 120, 0.13)",
    },
    ".cm-merge-a .cm-changedText": {
      backgroundColor: "rgba(222, 93, 104, 0.3)",
    },
    ".cm-merge-b .cm-changedText": {
      backgroundColor: "rgba(79, 184, 120, 0.3)",
    },
    ".cm-merge-spacer": {
      backgroundColor: "rgba(255, 255, 255, 0.02)",
    },
    ".cm-merge-gap": {
      backgroundColor: "#14161a",
      borderLeft: "1px solid #21252d",
      borderRight: "1px solid #21252d",
    },
  },
  { dark: true }
);

const scarpHighlightStyle = HighlightStyle.define([
  { tag: [t.keyword, t.modifier, t.operatorKeyword], color: "#c48df0" },
  { tag: [t.controlKeyword, t.moduleKeyword], color: "#cc96f5" },
  { tag: [t.name, t.deleted, t.character, t.macroName], color: "#d8dde8" },
  { tag: [t.propertyName], color: "#7db7f5" },
  { tag: [t.function(t.variableName), t.function(t.propertyName), t.labelName], color: "#68a3f8" },
  { tag: [t.color, t.constant(t.name), t.standard(t.name)], color: "#dca060" },
  { tag: [t.definition(t.name), t.separator], color: "#d8dde8" },
  { tag: [t.typeName, t.className, t.changed, t.annotation, t.self, t.namespace], color: "#dbba78" },
  { tag: [t.number, t.bool, t.null, t.atom], color: "#d89a4a" },
  { tag: [t.operator, t.url, t.escape, t.regexp, t.link, t.special(t.string)], color: "#5cb9c9" },
  { tag: [t.meta, t.comment], color: "#5c6578", fontStyle: "italic" },
  { tag: t.strong, fontWeight: "bold" },
  { tag: t.emphasis, fontStyle: "italic" },
  { tag: t.strikethrough, textDecoration: "line-through" },
  { tag: t.link, color: "#68a3f8", textDecoration: "underline" },
  { tag: t.heading, fontWeight: "bold", color: "#68a3f8" },
  { tag: [t.string, t.inserted], color: "#75bd82" },
  { tag: t.invalid, color: "#de5d68" },
  { tag: t.tagName, color: "#df737c" },
  { tag: t.attributeName, color: "#dca060" },
  { tag: t.punctuation, color: "#808aa0" },
]);

export const scarpTheme: Extension = [
  scarpEditorTheme,
  syntaxHighlighting(scarpHighlightStyle),
];
