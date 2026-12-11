import { RangeSetBuilder, type Extension } from "@codemirror/state";
import {
  Decoration,
  type DecorationSet,
  EditorView,
  ViewPlugin,
  type ViewUpdate,
} from "@codemirror/view";

function buildIndentDecorations(view: EditorView): DecorationSet {
  const builder = new RangeSetBuilder<Decoration>();
  const tabSize = view.state.tabSize || 2;

  for (const { from, to } of view.visibleRanges) {
    let pos = from;
    while (pos <= to) {
      const line = view.state.doc.lineAt(pos);
      const text = line.text;
      let cols = 0;
      for (let i = 0; i < text.length; i++) {
        const ch = text[i];
        if (ch === " ") {
          cols += 1;
        } else if (ch === "\t") {
          cols += tabSize - (cols % tabSize);
        } else {
          break;
        }
      }
      const levels = Math.floor(cols / tabSize);
      if (levels >= 1 && text.trim().length > 0) {
        builder.add(
          line.from,
          line.from,
          Decoration.line({
            class: "cm-scarp-ig",
            attributes: {
              style: `--ig-step: ${tabSize}ch; --ig-width: ${levels * tabSize}ch;`,
            },
          }),
        );
      }
      if (line.to >= to) break;
      pos = line.to + 1;
    }
  }
  return builder.finish();
}

export function indentGuidesExtension(): Extension {
  return ViewPlugin.fromClass(
    class {
      decorations: DecorationSet;
      constructor(view: EditorView) {
        this.decorations = buildIndentDecorations(view);
      }
      update(update: ViewUpdate) {
        if (
          update.docChanged ||
          update.viewportChanged ||
          update.startState.tabSize !== update.state.tabSize
        ) {
          this.decorations = buildIndentDecorations(update.view);
        }
      }
    },
    {
      decorations: (v) => v.decorations,
    },
  );
}
