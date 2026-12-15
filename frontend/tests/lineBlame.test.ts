// @vitest-environment jsdom
import { describe, expect, it } from "vitest";
import { EditorSelection, EditorState } from "@codemirror/state";
import { EditorView } from "@codemirror/view";
import {
  blameAt,
  lineBlameExtension,
  lineBlameField,
  lineBlameText,
  setLineBlame,
} from "../src/lib/editor/lineBlame";
import type { BlameLine } from "../bindings/scarp/internal/git/models";

const ZERO = "0000000000000000000000000000000000000000";

function blame(line: number, author: string, hash = `${line}`.repeat(40).slice(0, 40)): BlameLine {
  return {
    line,
    hash,
    shortHash: hash.slice(0, 8),
    author,
    relDate: "2 days ago",
    timestamp: 1_765_000_000,
    summary: `commit by ${author}`,
  };
}

function stateWith(doc: string, lines: BlameLine[]): EditorState {
  const s = EditorState.create({ doc, extensions: [lineBlameField] });
  return s.update({ effects: setLineBlame.of(lines) }).state;
}

function authorOfLine(s: EditorState, n: number) {
  const r = blameAt(s, s.doc.line(n).from);
  if (!r) return null;
  return r.uncommitted ? "uncommitted" : r.info?.author;
}

describe("current line blame", () => {
  const doc = "alpha\nbeta\ngamma";
  const lines = [blame(1, "Ann"), blame(2, "Bob"), blame(3, "Cid")];

  it("names the author of each line", () => {
    const s = stateWith(doc, lines);
    expect([1, 2, 3].map((n) => authorOfLine(s, n))).toEqual(["Ann", "Bob", "Cid"]);
  });

  it("keeps blame on the right lines after lines are inserted above", () => {
    let s = stateWith(doc, lines);
    s = s.update({ changes: { from: 0, insert: "new one\nnew two\n" } }).state;
    expect(authorOfLine(s, 1)).toBe("uncommitted");
    expect(authorOfLine(s, 2)).toBe("uncommitted");
    expect(authorOfLine(s, 3)).toBe("Ann");
    expect(authorOfLine(s, 4)).toBe("Bob");
    expect(authorOfLine(s, 5)).toBe("Cid");
  });

  it("keeps blame on the right lines after a line above is deleted", () => {
    let s = stateWith(doc, lines);
    s = s.update({ changes: { from: 0, to: "alpha\n".length } }).state;
    expect(authorOfLine(s, 2)).toBe("Cid");
  });

  it("says an edited line is not committed instead of naming the old author", () => {
    let s = stateWith(doc, lines);
    const beta = s.doc.line(2);
    s = s.update({ changes: { from: beta.to, insert: "!" } }).state;
    expect(authorOfLine(s, 1)).toBe("Ann");
    expect(authorOfLine(s, 2)).toBe("uncommitted");
    expect(authorOfLine(s, 3)).toBe("Cid");
  });

  it("marks only the new line when Enter is pressed at the end of a line", () => {
    let s = stateWith(doc, lines);
    s = s.update({ changes: { from: s.doc.line(1).to, insert: "\n" } }).state;
    expect([1, 2, 3, 4].map((n) => authorOfLine(s, n))).toEqual([
      "Ann",
      "uncommitted",
      "Bob",
      "Cid",
    ]);
  });

  it("marks a line when part of it is deleted, even at its start", () => {
    let s = stateWith(doc, lines);
    const beta = s.doc.line(2);
    s = s.update({ changes: { from: beta.from, to: beta.from + 2 } }).state;
    expect([1, 2, 3].map((n) => authorOfLine(s, n))).toEqual(["Ann", "uncommitted", "Cid"]);
  });

  it("does not mark the neighbours of a deleted line", () => {
    let s = stateWith(doc, lines);
    const beta = s.doc.line(2);
    s = s.update({ changes: { from: beta.from, to: beta.to + 1 } }).state;
    expect([1, 2].map((n) => authorOfLine(s, n))).toEqual(["Ann", "Cid"]);
  });

  it("treats the all-zero hash git gives to uncommitted lines as not committed", () => {
    const s = stateWith(doc, [blame(1, "Not Committed Yet", ZERO)]);
    expect(authorOfLine(s, 1)).toBe("uncommitted");
  });

  it("ignores blame for lines the document does not have", () => {
    const s = stateWith("one line", [blame(1, "Ann"), blame(7, "Ghost")]);
    expect(authorOfLine(s, 1)).toBe("Ann");
  });

  it("does not reset edit tracking when the same blame is applied again", () => {
    let s = stateWith(doc, lines);
    s = s.update({ changes: { from: 0, insert: "x\n" } }).state;
    s = s.update({ effects: setLineBlame.of(lines) }).state;
    expect(authorOfLine(s, 1)).toBe("uncommitted");
    expect(authorOfLine(s, 2)).toBe("Ann");
  });

  it("starts over with fresh blame after a save", () => {
    let s = stateWith(doc, lines);
    s = s.update({ changes: { from: 0, insert: "x\n" } }).state;
    const fresh = [blame(1, "Me"), ...lines.map((b) => ({ ...b, line: b.line + 1 }))];
    s = s.update({ effects: setLineBlame.of(fresh) }).state;
    expect(authorOfLine(s, 1)).toBe("Me");
    expect(authorOfLine(s, 2)).toBe("Ann");
  });

  it("shows nothing before blame arrives", () => {
    const s = EditorState.create({ doc, extensions: [lineBlameField] });
    expect(blameAt(s, 0)).toBeNull();
  });

  it("formats the annotation text", () => {
    const text = lineBlameText(blame(1, "Ann"), false);
    expect(text.startsWith("Ann, ")).toBe(true);
    expect(text.endsWith(" • commit by Ann")).toBe(true);
    expect(lineBlameText(null, true)).toBe("Not committed yet");
  });

  it("draws the annotation after the caret line only, and opens the commit on click", () => {
    const opened: string[] = [];
    const view = new EditorView({
      state: EditorState.create({
        doc,
        extensions: [lineBlameField, lineBlameExtension((h) => opened.push(h))],
      }),
      parent: document.body,
    });
    view.dispatch({ effects: setLineBlame.of(lines) });
    view.dispatch({ selection: EditorSelection.cursor(view.state.doc.line(2).from + 1) });
    const shown = view.dom.querySelectorAll(".cm-scarp-line-blame");
    expect(shown.length).toBe(1);
    expect(shown[0].textContent).toContain("Bob");
    expect(shown[0].closest(".cm-line")?.textContent).toContain("beta");
    shown[0].dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
    expect(opened).toEqual([lines[1].hash]);
    view.destroy();
  });
});
