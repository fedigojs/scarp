import { EditorView } from "@codemirror/view";
import { HighlightStyle, syntaxHighlighting } from "@codemirror/language";
import { tags as t } from "@lezer/highlight";
import type { Extension } from "@codemirror/state";

const scarpEditorTheme = EditorView.theme(
  {
    "&": {
      color: "var(--text-primary)",
      backgroundColor: "var(--bg-editor)",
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
      caretColor: "var(--accent)",
      padding: "8px 0 36vh 0",
    },
    ".cm-cursor, .cm-dropCursor": {
      borderLeftColor: "var(--accent)",
      borderLeftWidth: "2px",
    },
    "&.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground, .cm-selectionBackground, .cm-content ::selection":
      {
        backgroundColor: "color-mix(in srgb, var(--accent) 26%, transparent)",
      },
    ".cm-activeLine": {
      backgroundColor: "color-mix(in srgb, var(--text-primary) 2.6%, transparent)",
    },
    ".cm-activeLineGutter": {
      backgroundColor: "color-mix(in srgb, var(--text-primary) 3.5%, transparent)",
      color: "var(--text-primary)",
    },
    ".cm-gutters": {
      backgroundColor: "var(--bg-editor)",
      color: "var(--text-muted)",
      borderRight: "1px solid var(--border-subtle)",
      paddingRight: "2px",
      WebkitUserSelect: "none",
      userSelect: "none",
    },
    ".cm-lineNumbers .cm-gutterElement": {
      padding: "0 3px 0 5px",
      minWidth: "22px",
      cursor: "pointer",
    },
    ".cm-foldGutter .cm-gutterElement": {
      padding: "0 1px",
      minWidth: "10px",
      color: "var(--text-muted)",
    },
    ".cm-foldPlaceholder": {
      backgroundColor: "var(--bg-hover)",
      border: "1px solid var(--border-strong)",
      color: "var(--text-secondary)",
      borderRadius: "2px",
      padding: "0 4px",
      margin: "0 4px",
    },
    ".cm-matchingBracket, .cm-nonmatchingBracket": {
      backgroundColor: "color-mix(in srgb, var(--accent) 20%, transparent)",
      outline: "1px solid color-mix(in srgb, var(--accent) 45%, transparent)",
      borderRadius: "1px",
    },
    ".cm-selectionMatch": {
      backgroundColor: "color-mix(in srgb, var(--green) 15%, transparent)",
    },
    ".cm-searchMatch": {
      backgroundColor: "color-mix(in srgb, var(--yellow) 22%, transparent)",
      outline: "1px solid color-mix(in srgb, var(--yellow) 45%, transparent)",
    },
    ".cm-searchMatch.cm-searchMatch-selected": {
      backgroundColor: "color-mix(in srgb, var(--accent) 35%, transparent)",
    },
    ".cm-panels": {
      backgroundColor: "var(--bg-surface)",
      color: "var(--text-primary)",
      borderColor: "var(--border-subtle)",
    },
    ".cm-panels.cm-panels-top": {
      borderBottom: "1px solid var(--border-subtle)",
    },
    ".cm-panels.cm-panels-bottom": {
      borderTop: "1px solid var(--border-subtle)",
    },
    ".cm-panel.cm-search": {
      padding: "6px 10px",
      display: "flex",
      flexWrap: "wrap",
      alignItems: "center",
      gap: "6px",
      fontFamily: "var(--font-ui)",
      fontSize: "12px",
      backgroundColor: "var(--bg-surface)",
    },
    ".cm-panel.cm-search label": {
      display: "inline-flex",
      alignItems: "center",
      gap: "4px",
      color: "var(--text-secondary)",
      fontSize: "11px",
      cursor: "pointer",
    },
    ".cm-panel.cm-search button[name='close']": {
      color: "var(--text-secondary)",
      fontSize: "15px",
      lineHeight: "1",
      padding: "2px 6px",
      borderRadius: "3px",
      backgroundColor: "transparent",
      border: "none",
      cursor: "pointer",
    },
    ".cm-panel.cm-search button[name='close']:hover": {
      backgroundColor: "color-mix(in srgb, var(--text-primary) 8%, transparent)",
      color: "var(--text-bright)",
    },
    ".cm-textfield": {
      backgroundColor: "var(--bg-editor)",
      border: "1px solid var(--border-strong)",
      borderRadius: "3px",
      color: "var(--text-primary)",
      padding: "3px 7px",
      outline: "none",
      fontFamily: "var(--font-mono)",
      fontSize: "11.5px",
    },
    ".cm-textfield:focus": {
      borderColor: "var(--accent)",
    },
    ".cm-button": {
      backgroundImage: "none",
      backgroundColor: "var(--bg-hover)",
      border: "1px solid var(--border-strong)",
      borderRadius: "3px",
      color: "var(--text-primary)",
      padding: "2px 8px",
      fontSize: "11px",
      cursor: "pointer",
    },
    ".cm-button:hover": {
      backgroundColor: "var(--bg-active)",
    },
    /* Subtle vertical indent guides for Python / YAML / Go / TS */
    ".cm-line.cm-scarp-ig": {
      backgroundImage:
        "repeating-linear-gradient(to right, color-mix(in srgb, var(--text-primary) 6.5%, transparent) 0 1px, transparent 1px var(--ig-step, 2ch))",
      backgroundSize: "var(--ig-width, 0ch) 100%",
      backgroundPosition: "6px 0",
      backgroundRepeat: "no-repeat",
    },
    /* Dark autocomplete popup styling */
    ".cm-tooltip": {
      backgroundColor: "var(--bg-elevated)",
      border: "1px solid var(--border-strong)",
      borderRadius: "5px",
      boxShadow: "0 12px 32px var(--shadow-color)",
      color: "var(--text-primary)",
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
      backgroundColor: "var(--bg-selection)",
      color: "var(--text-bright)",
    },
    ".cm-completionDetail": {
      color: "var(--text-secondary)",
      fontStyle: "normal",
      fontSize: "10.5px",
    },
    /* MergeView / Side-by-side Diff styling. Its layout (.cm-mergeView and
       the editor wrappers) sits outside the editor, where an editor theme
       cannot reach; DiffView.svelte styles it. */
    ".cm-merge-a .cm-changedLine": {
      backgroundColor: "color-mix(in srgb, var(--red) 13%, transparent)",
    },
    ".cm-merge-b .cm-changedLine": {
      backgroundColor: "color-mix(in srgb, var(--green) 13%, transparent)",
    },
    ".cm-merge-a .cm-changedText": {
      backgroundColor: "color-mix(in srgb, var(--red) 30%, transparent)",
    },
    ".cm-merge-b .cm-changedText": {
      backgroundColor: "color-mix(in srgb, var(--green) 30%, transparent)",
    },
    ".cm-merge-spacer": {
      backgroundColor: "color-mix(in srgb, var(--text-primary) 2%, transparent)",
    },
    ".cm-merge-gap": {
      backgroundColor: "var(--bg-surface)",
      borderLeft: "1px solid var(--border-subtle)",
      borderRight: "1px solid var(--border-subtle)",
    },
  },
  { dark: true },
);

const scarpHighlightStyle = HighlightStyle.define([
  { tag: [t.keyword, t.modifier, t.operatorKeyword], color: "var(--syn-keyword)" },
  { tag: [t.controlKeyword, t.moduleKeyword], color: "var(--syn-keyword)" },
  { tag: [t.name, t.deleted, t.character, t.macroName], color: "var(--text-primary)" },
  { tag: [t.propertyName], color: "var(--syn-property)" },
  {
    tag: [t.function(t.variableName), t.function(t.propertyName), t.labelName],
    color: "var(--syn-func)",
  },
  { tag: [t.color, t.constant(t.name), t.standard(t.name)], color: "var(--syn-constant)" },
  { tag: [t.definition(t.name), t.separator], color: "var(--text-primary)" },
  {
    tag: [t.typeName, t.className, t.changed, t.annotation, t.self, t.namespace],
    color: "var(--syn-type)",
  },
  { tag: [t.number, t.bool, t.null, t.atom], color: "var(--syn-number)" },
  {
    tag: [t.operator, t.url, t.escape, t.regexp, t.link, t.special(t.string)],
    color: "var(--syn-operator)",
  },
  { tag: [t.meta, t.comment], color: "var(--syn-comment)", fontStyle: "italic" },
  { tag: t.strong, fontWeight: "bold" },
  { tag: t.emphasis, fontStyle: "italic" },
  { tag: t.strikethrough, textDecoration: "line-through" },
  { tag: t.link, color: "var(--syn-func)", textDecoration: "underline" },
  { tag: t.heading, fontWeight: "bold", color: "var(--syn-func)" },
  { tag: [t.string, t.inserted], color: "var(--syn-string)" },
  { tag: t.invalid, color: "var(--red)" },
  { tag: t.tagName, color: "var(--syn-tag)" },
  { tag: t.attributeName, color: "var(--syn-constant)" },
  { tag: t.punctuation, color: "var(--syn-punctuation)" },
]);

export const scarpTheme: Extension = [scarpEditorTheme, syntaxHighlighting(scarpHighlightStyle)];
