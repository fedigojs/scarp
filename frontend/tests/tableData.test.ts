import { describe, expect, it } from "vitest";
import {
  columnName,
  detectDelimiter,
  isNumeric,
  matchingRows,
  offsetIndex,
  parseDelimited,
  toClipboardText,
} from "../src/lib/editor/tableData";

describe("parseDelimited", () => {
  it("keeps delimiters, quotes and line breaks inside quoted fields", () => {
    expect(parseDelimited('a,"b, ""c""\r\nd",e\r\n1,,3\r\n', ",")).toEqual([
      ["a", 'b, "c"\r\nd', "e"],
      ["1", "", "3"],
    ]);
  });

  it("does not invent a row for the final line break, but keeps blank lines", () => {
    expect(parseDelimited("a,b\n\nc,d\n", ",")).toEqual([["a", "b"], [""], ["c", "d"]]);
    expect(parseDelimited("", ",")).toEqual([]);
  });

  it("keeps an empty last field with and without a final line break", () => {
    expect(parseDelimited("a,\n", ",")).toEqual([["a", ""]]);
    expect(parseDelimited("a,", ",")).toEqual([["a", ""]]);
  });

  it("drops the byte order mark, also before a quote", () => {
    expect(parseDelimited('\ufeff"ID",x', ",")).toEqual([["ID", "x"]]);
  });

  it("does not let a stray quote swallow the rest of the file", () => {
    expect(parseDelimited('"a,b\nc,d\n', ",")).toEqual([
      ['"a', "b"],
      ["c", "d"],
    ]);
    expect(parseDelimited("Кар'єрний 5\" центр,b\nc,d", ",")).toEqual([
      ["Кар'єрний 5\" центр", "b"],
      ["c", "d"],
    ]);
  });
});

describe("detectDelimiter", () => {
  it("finds semicolons in a file with decimal commas", () => {
    expect(detectDelimiter("Name;Sum;Share\nA;1,5;2,5\nB;3,5;4,5\n")).toBe(";");
  });

  it("is not misled by commas in a header or in quotes", () => {
    expect(detectDelimiter('"Name, first";Age\n"B, A";3\n')).toBe(";");
    expect(detectDelimiter("Name, first\tAge\nBob\t3\nAnn\t4\n")).toBe("\t");
  });

  it("falls back to the file type for a single column", () => {
    expect(detectDelimiter("one\ntwo\n", "a.csv")).toBe(",");
    expect(detectDelimiter("one\ntwo\n", "a.tsv")).toBe("\t");
  });
});

describe("grid helpers", () => {
  it("names columns past Z", () => {
    expect([0, 25, 26, 701, 702].map(columnName)).toEqual(["A", "Z", "AA", "ZZ", "AAA"]);
  });

  it("tells numbers from dates, phones and codes", () => {
    for (const n of ["1083984", "-1.5", "1,234,567.50", "12 500,00", "12.50%", "1e-5", ".5"])
      expect(isNumeric(n), n).toBe(true);
    for (const s of ["", "-", "2026-06-02", "1.2.3", "12a", "10:30", "1,2,3"])
      expect(isNumeric(s), s).toBe(false);
  });

  it("filters by any cell and never returns the header", () => {
    const rows = [["Status"], ["Missing"], ["ok"], ["status: x"]];
    expect(matchingRows(rows, "STATUS", 1)).toEqual([3]);
    expect(matchingRows(rows, "  ", 1)).toBeNull();
  });

  it("copies a block that pastes back into the same cells", () => {
    const cells = [
      ['say "hi"', "a\tb"],
      ["two\nlines", "plain, text"],
    ];
    expect(parseDelimited(toClipboardText(cells), "\t")).toEqual(cells);
    expect(toClipboardText([["two\nlines"]])).toBe("two\nlines");
  });

  it("finds the column at a scroll position", () => {
    const offsets = [0, 50, 120, 200];
    expect([0, 49, 50, 199, 200, 999].map((x) => offsetIndex(offsets, x))).toEqual([
      0, 0, 1, 2, 3, 3,
    ]);
  });
});
