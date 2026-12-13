import { describe, expect, it } from "vitest";
import { splitStatements, statementAt, toCSV } from "../src/lib/database/sqlSplit";

// The console runs "the statement at the cursor" and splits scripts before sending them to the
// server. A wrong split runs the wrong SQL against a real database.

const parts = (sql: string) => splitStatements(sql).map((r) => sql.slice(r.from, r.to).trim());

describe("splitStatements", () => {
  it("splits on top-level semicolons and drops empty statements", () => {
    expect(parts("select 1; select 2;;\n  ;select 3")).toEqual([
      "select 1",
      "select 2",
      "select 3",
    ]);
  });

  it("ignores semicolons inside strings, identifiers and comments", () => {
    const sql = [
      `insert into t values ('a;b', 'it''s; fine', "col;name", \`my;col\`);`,
      `-- comment; not a split`,
      `/* block; comment */ select 2;`,
      `# mysql comment; at line start`,
      `select 'it\\'s; mysql escaped'`,
    ].join("\n");
    expect(parts(sql)).toHaveLength(3);
    expect(parts(sql)[0]).toMatch(/^insert/);
    expect(parts(sql)[1]).toMatch(/select 2$/);
  });

  it("keeps PostgreSQL dollar-quoted function bodies whole", () => {
    const sql = `create function f() returns int as $$ begin return 1; end; $$ language plpgsql;
create function g() returns int as $body$ select 1; $body$ language sql;
select $1, 2;`;
    const p = parts(sql);
    expect(p).toHaveLength(3);
    expect(p[0]).toContain("end; $$ language plpgsql");
    expect(p[1]).toContain("$body$ language sql");
    expect(p[2]).toBe("select $1, 2");
  });

  it("does not run away on an unterminated string or comment", () => {
    expect(parts("select 1; select 'open")).toEqual(["select 1", "select 'open"]);
    expect(parts("select 1; /* open")).toEqual(["select 1", "/* open"]);
  });
});

describe("statementAt", () => {
  const sql = "select 1;\nselect 2;\n\nselect 3";
  const at = (pos: number) => {
    const r = statementAt(sql, pos);
    return r && sql.slice(r.from, r.to).trim();
  };
  it("picks the statement under the cursor, including right after its semicolon", () => {
    expect(at(0)).toBe("select 1");
    expect(at(sql.indexOf("2"))).toBe("select 2");
    expect(at(sql.indexOf("2;") + 2)).toBe("select 2");
    expect(at(sql.length)).toBe("select 3");
  });
  it("returns null for an empty editor", () => {
    expect(statementAt("  \n ", 1)).toBeNull();
  });
});

describe("toCSV", () => {
  it("quotes cells that would break the format and keeps NULL empty", () => {
    expect(
      toCSV(
        ["a", "b"],
        [
          ["x,y", 'say "hi"'],
          [null, "line\nbreak"],
        ],
      ),
    ).toBe('a,b\n"x,y","say ""hi"""\n,"line\nbreak"');
  });
});
