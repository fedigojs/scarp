import { describe, expect, it } from "vitest";
import { absFromGitPath, gitPrefix, toGitPath } from "../src/lib/git/repoPaths";

describe("project opened as a sub-folder of a git repository", () => {
  const project = "/dev/mono/backend";
  const repo = "/dev/mono";

  it("editor paths get the sub-folder prefix for git", () => {
    // backend/README.md, not the repository's own README.md
    expect(toGitPath(project, repo, "README.md")).toBe("backend/README.md");
    expect(toGitPath(project, repo, "app/main.py")).toBe("backend/app/main.py");
  });

  it("git paths map back to files under the repository root", () => {
    expect(absFromGitPath(project, repo, "backend/README.md")).toBe("/dev/mono/backend/README.md");
  });

  it("changes nothing when the project is the repository", () => {
    expect(gitPrefix(repo, repo)).toBe("");
    expect(toGitPath(repo, `${repo}/`, "a.ts")).toBe("a.ts");
    expect(absFromGitPath(repo, repo, "a.ts")).toBe("/dev/mono/a.ts");
  });

  it("does not treat a sibling folder with a common prefix as a sub-folder", () => {
    expect(gitPrefix("/dev/mono-tools", "/dev/mono")).toBe("");
  });

  it("falls back to project paths while the repository root is unknown", () => {
    expect(toGitPath(project, null, "a.ts")).toBe("a.ts");
    expect(absFromGitPath(project, undefined, "a.ts")).toBe("/dev/mono/backend/a.ts");
  });
});
