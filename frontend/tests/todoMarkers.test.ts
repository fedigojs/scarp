import { describe, expect, it } from "vitest";
import { findTodoMarker, syntaxForPath } from "../src/lib/todo/markers";

// Lines the TODO panel used to list in the Scarp repo itself. None of them is a
// TODO comment: prose in docs, string literals listing the tag names, a test's
// failure message, and a comment that merely talks about markers.
const FALSE_POSITIVES: [string, string][] = [
  [
    "README.md",
    "- **Code Formatting (`⌥⌘L`) & TODO Scanner** — Built-in JSON formatter plus `goimports`/`gofmt`, `ruff`/`black`, `prettier`, and `rustfmt`; project-wide **TODO Panel** scanning `TODO`, `FIXME`, `HACK`, `XXX`, `BUG`, and `NOTE` across local and remote workspaces with tag filters and jump-to-line.",
  ],
  [
    "README.md",
    "│   │       └── components/    # Git Log, PRs, Database, Commit, Rebase, Reflog, Remotes, Docker, SSH, Debug, Profiler, TODO & Settings",
  ],
  [
    "docs/FEATURES.md",
    "- **TODO Panel:** scans the active workspace (local or Remote SSH) for `TODO`, `FIXME`, `HACK`, `XXX`, `BUG`, and `NOTE` markers with tag toggles, text filtering, grouped file tree, and click-to-jump.",
  ],
  [
    "docs/FEATURES.md",
    "- **Bottom Tool Windows:** the bottom panel shows one tool at a time with only its own tabs: **Terminal** (⌘\\`), **Run** (run configuration output, Tests, Profiler; ⌘4), **Debug** (⌘5), **Problems** (Problems, TODO; ⌘6), **Database** (⌘7).",
  ],
  [
    "frontend/src/lib/components/TodoPanel.svelte",
    '  const TAGS = ["TODO", "FIXME", "HACK", "XXX", "BUG", "NOTE"] as const;',
  ],
  [
    "frontend/src/lib/components/TodoPanel.svelte",
    '  // Word-bounded, upper-case markers as used in comments: "TODO:", "FIXME(igor)", "// XXX".',
  ],
  [
    "frontend/src/lib/components/TodoPanel.svelte",
    '  let activeTags = $state<Set<Tag>>(new Set(["TODO", "FIXME", "HACK", "XXX", "BUG"]));',
  ],
  ["frontend/src/lib/components/TodoPanel.svelte", '            "TODO") as Tag;'],
  [
    "frontend/src/lib/components/TodoPanel.svelte",
    '      <div class="empty">No matching TODO / FIXME comments.</div>',
  ],
  ["frontend/src/lib/state/toolWindows.ts", '  todo: "TODO",'],
  ["frontend/src/lib/state/toolWindows.ts", '  problems: "Problems & TODO (Cmd+6)",'],
  [
    "internal/remotehelper/client/install_test.go",
    '\t\tt.Fatal("SECURITY BUG: binary was chmodded/executed despite checksum mismatch")',
  ],
];

describe("TODO panel ignores lines that only mention markers", () => {
  for (const [path, line] of FALSE_POSITIVES) {
    it(`${path}: ${line.trim().slice(0, 60)}`, () => {
      expect(findTodoMarker(path, line)).toBeNull();
    });
  }

  it("ignores markers in strings and prose comments in other languages", () => {
    expect(findTodoMarker("a.py", 'print("# TODO: not a comment")')).toBeNull();
    expect(findTodoMarker("a.go", 'msg := "// FIXME later"')).toBeNull();
    expect(findTodoMarker("a.ts", "// see the TODO panel for details")).toBeNull();
    expect(findTodoMarker("a.ts", "const TODO_LIST = 1; // TODOS")).toBeNull();
    expect(findTodoMarker("a.sh", 'echo "${#TODO}"')).toBeNull();
    expect(findTodoMarker("notes.md", "We still have a TODO: write docs")).toBeNull();
    expect(findTodoMarker("notes.md", "Use `// TODO:` comments")).toBeNull();
  });
});

describe("TODO panel finds real marker comments", () => {
  const cases: [string, string, string, string][] = [
    // path, line, tag, text
    ["a.go", "\t// TODO: handle EOF", "TODO", "handle EOF"],
    ["a.go", '\tx := parse("http://x") // FIXME(igor): slow', "FIXME", "(igor): slow"],
    ["a.ts", "  /* XXX */", "XXX", ""],
    ["a.ts", "   * HACK: works around a WebKit bug", "HACK", "works around a WebKit bug"],
    ["a.ts", "foo(); // fast path, FIXME: slow on big files", "FIXME", "slow on big files"],
    ["a.py", "    return x  # NOTE: cached", "NOTE", "cached"],
    ["a.js", "// @ts-expect-error TODO fix the types", "TODO", "fix the types"],
    ["a.js", "warnings: w, // set afterwards. TODO apply sourcemap", "TODO", "apply sourcemap"],
    ["a.js", "const v = /** @type {X} */ (a); // TODO do we need it?", "TODO", "do we need it?"],
    ["a.ts", "  /* XXX */ call();", "XXX", ""],
    ["a.js", "// keep legacy APIs (TODO 6.0 remove)", "TODO", "6.0 remove)"],
    ["a.py", "# TODO", "TODO", ""],
    ["q.sql", "SELECT 1; -- BUG: wrong on empty table", "BUG", "wrong on empty table"],
    ["App.svelte", "<!-- TODO: dark theme -->", "TODO", "dark theme"],
    ["App.svelte", "  // TODO tidy up", "TODO", "tidy up"],
    ["notes.md", "<!-- FIXME: outdated screenshot -->", "FIXME", "outdated screenshot"],
    ["notes.md", "TODO: write the intro", "TODO", "write the intro"],
    ["notes.md", "- [ ] TODO: release notes", "TODO", "release notes"],
    ["lib.rs", "fn f<'a>(x: &'a str) {} // TODO: lifetimes", "TODO", "lifetimes"],
    ["Dockerfile", "RUN make # HACK: pin version", "HACK", "pin version"],
    ["C:\\src\\app\\main.go", "// TODO: windows path", "TODO", "windows path"],
  ];
  for (const [path, line, tag, text] of cases) {
    it(`${path}: ${line.trim()}`, () => {
      const m = findTodoMarker(path, line);
      expect(m).not.toBeNull();
      expect(m!.tag).toBe(tag);
      expect(m!.text).toBe(text);
      expect(line.slice(m!.index, m!.index + tag.length)).toBe(tag);
    });
  }

  it("reports the marker position in characters, not bytes", () => {
    // Multi-byte text before the marker used to shift the shown text ("tings").
    const line = "const s = '⌘└──'; // TODO: after unicode";
    const m = findTodoMarker("a.ts", line)!;
    expect(m.index).toBe(line.indexOf("TODO"));
    expect(m.text).toBe("after unicode");
  });

  it("maps file names to comment syntax", () => {
    expect(syntaxForPath("Makefile")).toBe("hash");
    expect(syntaxForPath(".env")).toBe("hash");
    expect(syntaxForPath("README.md")).toBe("markdown");
    expect(syntaxForPath("x.unknownext")).toBe("any");
  });
});
