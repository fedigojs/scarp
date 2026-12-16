import { describe, expect, it } from "vitest";
import { chooseGitDir } from "../src/lib/git/activeRepo";

describe("repository of a monorepo the Git tools work on", () => {
  const projectRoot = "/dev/mono";
  const own = { root: "/dev/mono", rel: "" };
  const api = { root: "/dev/mono/api", rel: "api" };
  const web = { root: "/dev/mono/web", rel: "web" };

  it("uses the project's own repository by default", () => {
    expect(chooseGitDir({ projectRoot, repos: [own, api] })).toBe("/dev/mono");
    expect(chooseGitDir({ projectRoot, repos: [] })).toBe("/dev/mono");
  });

  it("uses the first sub-project repository when the project folder has none", () => {
    expect(chooseGitDir({ projectRoot, repos: [api, web] })).toBe("/dev/mono/api");
  });

  it("keeps the picked repository", () => {
    expect(chooseGitDir({ projectRoot, repos: [own, api, web], chosen: web.root })).toBe(web.root);
  });

  it("ignores a pick whose repository is gone", () => {
    expect(chooseGitDir({ projectRoot, repos: [api], chosen: web.root })).toBe(api.root);
    expect(chooseGitDir({ projectRoot, repos: [own], chosen: web.root })).toBe("/dev/mono");
  });
});
