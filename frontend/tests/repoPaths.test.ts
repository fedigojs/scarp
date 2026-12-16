import { describe, expect, it } from "vitest";
import { absFromGitPath, gitPrefix, projectPathOfGit, toGitPath } from "../src/lib/git/repoPaths";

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

describe("monorepo whose sub-project has its own repository", () => {
  const project = "/dev/mono";
  const repo = "/dev/mono/api";

  it("maps the sub-project's files to repository paths", () => {
    expect(toGitPath(project, repo, "api/app/main.py")).toBe("app/main.py");
    expect(absFromGitPath(project, repo, "app/main.py")).toBe("/dev/mono/api/app/main.py");
    expect(projectPathOfGit(project, repo, "app/main.py")).toBe("api/app/main.py");
  });

  it("never maps a file outside the sub-project onto one inside it", () => {
    // The monorepo's own README.md is not api/README.md: blame, gutter and rollback of the
    // wrong file would follow.
    expect(toGitPath(project, repo, "README.md")).toBe("../README.md");
    expect(toGitPath(project, repo, "web/api/x.ts")).toBe("../web/api/x.ts");
    expect(toGitPath(project, "/dev/mono/ap", "api/x.ts")).toBe("../api/x.ts");
  });

  it("keeps file-tree marks of a project inside a repository", () => {
    expect(projectPathOfGit("/dev/mono/backend", "/dev/mono", "backend/a.py")).toBe("a.py");
    expect(projectPathOfGit("/dev/mono/backend", "/dev/mono", "web/a.ts")).toBeNull();
  });
});
