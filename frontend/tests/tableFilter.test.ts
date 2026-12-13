import { describe, expect, it } from "vitest";
import {
  columnFilterSQL,
  columnKind,
  completionContext,
  ident,
  joinConditions,
  sqlLiteral,
} from "../src/lib/database/tableFilter";

// These build the WHERE clause the table view sends to the database. A mistake here shows
// (or edits) the wrong rows, or lets a value break out of its literal.

describe("sqlLiteral", () => {
  it("never lets a value escape its quotes", () => {
    expect(sqlLiteral("postgres", "O'Brien", "text")).toBe("'O''Brien'");
    expect(sqlLiteral("mysql", "a\\' OR 1=1 -- ", "text")).toBe("'a\\\\'' OR 1=1 -- '");
    expect(sqlLiteral("postgres", "1; drop table t", "number")).toBe("'1; drop table t'");
  });
  it("keeps numbers bare only in number columns", () => {
    expect(sqlLiteral("postgres", "-12.5e3", "number")).toBe("-12.5e3");
    expect(sqlLiteral("postgres", "42", "text")).toBe("'42'");
    expect(sqlLiteral("postgres", null, "text")).toBe("NULL");
  });
});

describe("ident", () => {
  it("quotes names that are reserved, mixed case (postgres) or unusual", () => {
    expect(ident("postgres", "user")).toBe('"user"');
    expect(ident("postgres", "UserId")).toBe('"UserId"');
    expect(ident("mysql", "UserId")).toBe("UserId");
    expect(ident("mysql", "my`col")).toBe("`my``col`");
    expect(ident("postgres", 'a"b')).toBe('"a""b"');
  });
});

describe("columnKind", () => {
  it.each([
    ["integer", "number"],
    ["numeric(10,2)", "number"],
    ["tinyint(1)", "bool"],
    ["boolean", "bool"],
    ["timestamp with time zone", "date"],
    ["interval", "text"],
    ["bytea", "binary"],
    ["varchar(20)", "text"],
  ])("%s -> %s", (type, kind) => expect(columnKind(type)).toBe(kind));
});

describe("columnFilterSQL", () => {
  const sql = (f: Parameters<typeof columnFilterSQL>[3]) =>
    columnFilterSQL("postgres", "status", "text", f);

  it("includes NULL rows only when NULL is picked", () => {
    expect(sql({ type: "values", except: false, values: ["a", "b"] })).toBe("status IN ('a', 'b')");
    expect(sql({ type: "values", except: false, values: ["a", null] })).toBe(
      "(status = 'a' OR status IS NULL)",
    );
    expect(sql({ type: "values", except: false, values: [null] })).toBe("status IS NULL");
    expect(sql({ type: "values", except: false, values: [] })).toBe("1 = 0");
  });

  it("'all except' keeps NULL rows unless NULL is excluded (NOT IN drops NULLs)", () => {
    expect(sql({ type: "values", except: true, values: ["a"] })).toBe(
      "(status <> 'a' OR status IS NULL)",
    );
    expect(sql({ type: "values", except: true, values: ["a", null] })).toBe("status <> 'a'");
    expect(sql({ type: "values", except: true, values: [null] })).toBe("status IS NOT NULL");
    expect(sql({ type: "values", except: true, values: [] })).toBe("");
  });

  it("builds open and closed ranges", () => {
    expect(columnFilterSQL("postgres", "n", "number", { type: "range", from: "1", to: "" })).toBe(
      "n >= 1",
    );
    expect(
      columnFilterSQL("postgres", "n", "number", { type: "range", from: " 1 ", to: "5" }),
    ).toBe("n >= 1 AND n <= 5");
  });
});

describe("joinConditions", () => {
  it("wraps OR conditions so AND binds them as a whole", () => {
    expect(joinConditions(["a = 1 OR b = 2", "c = 3"])).toBe("(a = 1 OR b = 2) AND c = 3");
    expect(joinConditions(["(a = 1 OR b = 2)", "c = 3"])).toBe("(a = 1 OR b = 2) AND c = 3");
  });

  it("wraps an OR between two parenthesized groups", () => {
    // Starts with "(" and ends with ")" but the parentheses are not one group.
    expect(joinConditions(["(a = 1) OR (b = 2)", "c = 3"])).toBe("((a = 1) OR (b = 2)) AND c = 3");
    expect(joinConditions(["(s = ')') OR s = 'x'", "c = 3"])).toBe(
      "((s = ')') OR s = 'x') AND c = 3",
    );
  });

  it("passes a single condition through and skips empty ones", () => {
    expect(joinConditions(["", "  a = 1 OR b = 2 ", ""])).toBe("a = 1 OR b = 2");
    expect(joinConditions([])).toBe("");
  });
});

describe("completionContext", () => {
  const cols = ["id", "status", "created_at"];
  it.each([
    ["", { kind: "column", prefix: "" }],
    ["sta", { kind: "column", prefix: "sta" }],
    ["status ", { kind: "operator", prefix: "", column: "status" }],
    ["status = 'ac", { kind: "value", prefix: "ac", column: "status", quoted: true }],
    ["status IN ('a', ", { kind: "value", prefix: "", column: "status", quoted: false }],
    ["id BETWEEN 1 AND ", { kind: "value", prefix: "", column: "id", quoted: false }],
    ["status = 'a' ", { kind: "logic", prefix: "" }],
    ["status = 'a' AND ", { kind: "column", prefix: "" }],
    ["status IS ", { kind: "is", prefix: "" }],
  ])("%j", (before, want) => expect(completionContext(before, cols)).toEqual(want));
});
