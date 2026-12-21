import { describe, expect, it } from "vitest";
import { foldersToReveal } from "../src/lib/state/treeReveal";

describe("foldersToReveal", () => {
  it("lists every folder between the root and the file, outermost first", () => {
    expect(foldersToReveal("/repo", "/repo/backend/src/common/imports/engine.py")).toEqual([
      "/repo/backend",
      "/repo/backend/src",
      "/repo/backend/src/common",
      "/repo/backend/src/common/imports",
    ]);
  });

  it("needs no folders for a file at the root", () => {
    expect(foldersToReveal("/repo", "/repo/go.mod")).toEqual([]);
  });

  it("accepts a root with a trailing slash", () => {
    expect(foldersToReveal("/repo/", "/repo/a/b.ts")).toEqual(["/repo/a"]);
  });

  it("does not take a sibling folder with the same prefix for the root", () => {
    expect(foldersToReveal("/repo", "/repo-old/a.ts")).toBeNull();
  });

  it("refuses a file outside the project", () => {
    expect(foldersToReveal("/repo", "/usr/local/go/src/fmt/print.go")).toBeNull();
    expect(foldersToReveal("/repo", "/repo")).toBeNull();
  });

  it("works for remote projects", () => {
    expect(foldersToReveal("ssh://box/srv/app", "ssh://box/srv/app/api/main.go")).toEqual([
      "ssh://box/srv/app/api",
    ]);
  });
});
