import { describe, expect, it } from "vitest";
import { dockerHostToFollow } from "../src/lib/state/dockerHost";

describe("Docker host follows the active project", () => {
  it("keeps a host picked on purpose when the tool mounts later", () => {
    // Remote SSH "Docker" on server prod while a local project is active: the host is chosen
    // for this project, so the tool showing up afterwards must not switch to Local Docker.
    expect(dockerHostToFollow("/p/app", "/p/app", "", "prod", null)).toBeNull();
  });

  it("switches to the new project's host", () => {
    expect(dockerHostToFollow("ssh://prod/srv", "/p/app", "prod", "", "")).toBe("prod");
    expect(dockerHostToFollow("/p/app", "ssh://prod/srv", "", "prod", "prod")).toBe("");
  });

  it("loads the project's host the first time", () => {
    expect(dockerHostToFollow("/p/app", null, "", "", null)).toBe("");
  });

  it("does not reload a host that is already shown", () => {
    expect(dockerHostToFollow("/p/b", "/p/a", "", "", "")).toBeNull();
  });
});
