// Current line blame: the author, date and subject of the commit that last changed the caret
// line, greyed out after the end of that line (Settings → Git → Current Line Blame).
//
// Blame comes from `git blame` of the file on disk, so its line numbers are only right for the
// document it was loaded for. The field below pins each annotation to the start of its line and
// maps it through every edit, and remembers the edited ranges: an edited line says
// "Not committed yet" instead of naming whoever wrote the old text.

import {
  EditorState,
  MapMode,
  RangeSet,
  RangeValue,
  StateEffect,
  StateField,
  type Extension,
  type Range,
} from "@codemirror/state";
import {
  Decoration,
  EditorView,
  ViewPlugin,
  WidgetType,
  type DecorationSet,
  type ViewUpdate,
} from "@codemirror/view";
import type { BlameLine } from "../../../bindings/scarp/internal/git/models";

class BlameMark extends RangeValue {
  constructor(readonly info: BlameLine) {
    super();
  }
  // The mark sits on the first character of its line: once that is deleted the line is gone
  // (or edited, which the edit marks report), so the mark must not slide onto the next line.
  mapMode = MapMode.TrackAfter;
  eq(other: BlameMark) {
    return other.info === this.info;
  }
}

class EditMark extends RangeValue {}
const editMark = new EditMark();

interface LineBlameState {
  /** The array these marks were built from, so the same blame is not applied twice. */
  source: readonly BlameLine[] | null;
  marks: RangeSet<BlameMark>;
  edits: RangeSet<EditMark>;
}

/** Replaces the blame of the document. It must describe the document as it is now. */
export const setLineBlame = StateEffect.define<readonly BlameLine[]>();

const empty: LineBlameState = { source: null, marks: RangeSet.empty, edits: RangeSet.empty };

function build(state: EditorState, lines: readonly BlameLine[]): LineBlameState {
  const ranges: Range<BlameMark>[] = [];
  const doc = state.doc;
  const sorted = [...lines].sort((a, b) => a.line - b.line);
  let last = 0;
  for (const b of sorted) {
    if (b.line < 1 || b.line > doc.lines || b.line === last) continue;
    last = b.line;
    ranges.push(new BlameMark(b).range(doc.line(b.line).from));
  }
  return { source: lines, marks: RangeSet.of(ranges), edits: RangeSet.empty };
}

/**
 * The part of the new document one change really edited, or null when it only added or removed
 * whole lines next to others. Without this, typing Enter at the end of a line, or deleting the
 * line above, would mark a line that is still exactly as committed.
 */
function editedSpan(
  deleted: string,
  inserted: string,
  from: number,
  to: number,
  state: EditorState,
): [number, number] | null {
  if (!inserted) {
    const atLineStart = state.doc.lineAt(from).from === from;
    const atLineEnd = state.doc.lineAt(from).to === from;
    if ((deleted.endsWith("\n") && atLineStart) || (deleted.startsWith("\n") && atLineEnd)) {
      return null;
    }
    return [from, from];
  }
  if (!deleted) {
    // "\nx" typed at the end of a line is a new line below it; "x\n" at the start, one above.
    if (inserted.startsWith("\n") && state.doc.lineAt(from).to === from) return [from + 1, to];
    if (inserted.endsWith("\n") && state.doc.lineAt(to).from === to) return [from, to - 1];
  }
  return [from, to];
}

/** Whether an edit span covers part of the line [lineFrom, lineTo]. */
function touches(from: number, to: number, lineFrom: number, lineTo: number): boolean {
  if (from === to) return from >= lineFrom && from <= lineTo;
  return from <= lineTo && to > lineFrom;
}

export const lineBlameField = StateField.define<LineBlameState>({
  create: () => empty,
  update(value, tr) {
    for (const e of tr.effects) {
      if (e.is(setLineBlame)) {
        value = e.value === value.source ? value : build(tr.state, e.value);
      }
    }
    if (!tr.docChanged || value.source === null) return value;
    const added: Range<EditMark>[] = [];
    tr.changes.iterChanges((fromA, toA, fromB, toB, insertedText) => {
      const edit = editedSpan(
        tr.startState.doc.sliceString(fromA, toA),
        insertedText.toString(),
        fromB,
        toB,
        tr.state,
      );
      if (edit) added.push(editMark.range(edit[0], edit[1]));
    });
    return {
      source: value.source,
      marks: value.marks.map(tr.changes),
      edits: value.edits.map(tr.changes).update({ add: added, sort: true }),
    };
  },
});

const ZERO_HASH = /^0+$/;

/**
 * Blame of the line that holds `pos`. `null` when there is no blame for it; `uncommitted` when
 * the line was edited since the blame was taken, or git itself says it is not committed yet.
 */
export function blameAt(
  state: EditorState,
  pos: number,
): { info: BlameLine | null; uncommitted: boolean } | null {
  const value = state.field(lineBlameField, false);
  if (!value || value.source === null) return null;
  const line = state.doc.lineAt(pos);
  let edited = false;
  value.edits.between(line.from, line.to, (from, to) => {
    if (!touches(from, to, line.from, line.to)) return;
    edited = true;
    return false;
  });
  if (edited) return { info: null, uncommitted: true };
  let info: BlameLine | null = null;
  value.marks.between(line.from, line.from, (from, _to, mark) => {
    if (from !== line.from) return;
    info = mark.info;
    return false;
  });
  if (!info) return null;
  const found: BlameLine = info;
  return { info: found, uncommitted: ZERO_HASH.test(found.hash) };
}

function formatDate(ts: number): string {
  if (!ts) return "";
  return new Date(ts * 1000).toLocaleString(undefined, {
    dateStyle: "short",
    timeStyle: "short",
  });
}

/** The text shown after the line, e.g. "Jane Doe, 10.12.2026, 13:05 • fix: something". */
export function lineBlameText(info: BlameLine | null, uncommitted: boolean): string {
  if (uncommitted || !info) return "Not committed yet";
  const date = formatDate(info.timestamp);
  const who = date ? `${info.author}, ${date}` : info.author;
  return info.summary ? `${who} • ${info.summary}` : who;
}

class LineBlameWidget extends WidgetType {
  constructor(
    readonly text: string,
    readonly title: string,
    readonly hash: string,
    readonly onClick?: (hash: string) => void,
  ) {
    super();
  }
  eq(other: LineBlameWidget) {
    return other.text === this.text && other.hash === this.hash && other.title === this.title;
  }
  toDOM() {
    const el = document.createElement("span");
    el.className = "cm-scarp-line-blame";
    // Commit metadata comes from the repository (untrusted), so never build it as HTML.
    el.textContent = this.text;
    el.title = this.title;
    if (this.hash && this.onClick) {
      el.classList.add("clickable");
      const hash = this.hash;
      el.onmousedown = (e) => {
        e.preventDefault();
        e.stopPropagation();
        this.onClick?.(hash);
      };
    }
    return el;
  }
  ignoreEvent() {
    return true;
  }
}

function decorationsFor(view: EditorView, onClick?: (hash: string) => void): DecorationSet {
  const sel = view.state.selection.main;
  const res = blameAt(view.state, sel.head);
  if (!res) return Decoration.none;
  const line = view.state.doc.lineAt(sel.head);
  // A selection over several lines is not about one line any more.
  if (view.state.doc.lineAt(sel.anchor).number !== line.number) return Decoration.none;
  const { info, uncommitted } = res;
  const committed = !uncommitted && info;
  const title = committed
    ? `${info.shortHash} · ${info.author} (${info.relDate})\n${info.summary}\nClick to show the commit in Git Log`
    : "This line has changes that are not committed";
  const widget = new LineBlameWidget(
    lineBlameText(info, uncommitted),
    title,
    committed ? info.hash : "",
    onClick,
  );
  return Decoration.set([Decoration.widget({ widget, side: 1 }).range(line.to)]);
}

/**
 * The caret-line annotation. {@link lineBlameField} must be in the state too (it is kept even
 * while the annotation is off, so edits made meanwhile are still tracked); feed it with
 * {@link setLineBlame}.
 */
export function lineBlameExtension(onClick?: (hash: string) => void): Extension {
  return [
    ViewPlugin.fromClass(
      class {
        decorations: DecorationSet;
        constructor(view: EditorView) {
          this.decorations = decorationsFor(view, onClick);
        }
        update(u: ViewUpdate) {
          if (
            u.docChanged ||
            u.selectionSet ||
            u.startState.field(lineBlameField, false) !== u.state.field(lineBlameField, false)
          ) {
            this.decorations = decorationsFor(u.view, onClick);
          }
        }
      },
      { decorations: (v) => v.decorations },
    ),
  ];
}
