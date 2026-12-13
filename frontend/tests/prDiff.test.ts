import { describe, expect, it } from "vitest";
import {
  extractSuggestions,
  parseUnifiedPatch,
  splitBodyWithSuggestions,
} from "../src/lib/git/prDiff";

describe("parseUnifiedPatch", () => {
  it("tracks old/new line numbers and sides across multiple hunks", () => {
    const patch = [
      "@@ -10,4 +10,5 @@ func a()",
      " keep1",
      "-oldLine",
      "+newLine1",
      "+newLine2",
      " keep2",
      "@@ -30,2 +31,2 @@ func b()",
      "-gone",
      "+here",
      "\\ No newline at end of file",
    ].join("\n");

    const rows = parseUnifiedPatch(patch);
    expect(rows.map((r) => [r.kind, r.oldLine, r.newLine, r.side, r.commentLine])).toEqual([
      ["hunk", null, null, null, null],
      ["ctx", 10, 10, "RIGHT", 10],
      ["del", 11, null, "LEFT", 11],
      ["add", null, 11, "RIGHT", 11],
      ["add", null, 12, "RIGHT", 12],
      ["ctx", 12, 13, "RIGHT", 13],
      ["hunk", null, null, null, null],
      ["del", 30, null, "LEFT", 30],
      ["add", null, 31, "RIGHT", 31],
      ["meta", null, null, null, null],
    ]);
    expect(rows[3].text).toBe("newLine1");
    expect(rows[2].text).toBe("oldLine");
    expect(rows[1].hunkIndex).toBe(0);
    expect(rows[7].hunkIndex).toBe(1);
  });

  it("returns empty list for empty patch", () => {
    expect(parseUnifiedPatch("")).toEqual([]);
  });
});

describe("splitBodyWithSuggestions & extractSuggestions", () => {
  it("extracts suggestion blocks while leaving regular code blocks as markdown", () => {
    const body = [
      "Please simplify this:",
      "```suggestion",
      "const x = 1;",
      "const y = 2;",
      "```",
      "Example usage:",
      "```ts",
      "console.log(x);",
      "```",
    ].join("\n");

    const segs = splitBodyWithSuggestions(body);
    expect(segs).toEqual([
      { kind: "markdown", text: "Please simplify this:" },
      { kind: "suggestion", code: "const x = 1;\nconst y = 2;", index: 0 },
      { kind: "markdown", text: "Example usage:\n```ts\nconsole.log(x);\n```" },
    ]);
  });

  it("supports empty suggestion blocks (line deletion) and 4-backtick fences", () => {
    const delBody = "Drop unused line:\n```suggestion\n```";
    expect(extractSuggestions(delBody)).toEqual([""]);

    const nestedFence = ["````suggestion", "```md", "hello", "```", "````"].join("\n");
    expect(extractSuggestions(nestedFence)).toEqual(["```md\nhello\n```"]);
  });

  it("does not extract a ```suggestion nested inside a 4-backtick non-suggestion block", () => {
    const doc = ["````md", "```suggestion", "not real", "```", "````"].join("\n");
    expect(extractSuggestions(doc)).toEqual([]);
  });
});
