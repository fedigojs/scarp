import { describe, expect, it } from "vitest";
import { filterListeners } from "../src/lib/ports/portsView";
import type { Listener } from "../bindings/scarp/internal/ports/models";

function listener(port: number, process: string, extra: Partial<Listener> = {}): Listener {
  return {
    port,
    addresses: ["0.0.0.0"],
    loopback: false,
    pid: port * 10,
    process,
    command: process,
    user: "kate",
    uid: 501,
    system: false,
    protected: "",
    owner: { kind: "", label: "" },
    ...extra,
  };
}

const list = [
  listener(3000, "node", { owner: { kind: "run", label: "npm run dev", sessionId: "term-1" } }),
  listener(5000, "ControlCenter", { system: true }),
  listener(5432, "com.docker.backend", {
    owner: { kind: "docker", label: "db", container: "db" },
  }),
];

describe("ports filter", () => {
  it("hides system processes by default but still answers 'who holds port N'", () => {
    const shown = filterListeners(list, { query: "", hideSystem: true });
    expect(shown.map((l) => l.port)).toEqual([3000, 5432]);
    // AirPlay holds 5000 on macOS: a search for the port must find it, or the user is left
    // guessing why their server cannot bind.
    expect(
      filterListeners(list, { query: "5000", hideSystem: true }).map((l) => l.process),
    ).toEqual(["ControlCenter"]);
    expect(filterListeners(list, { query: ":5000", hideSystem: true })).toHaveLength(1);
  });

  it("matches the owner, so a run configuration or container name finds its port", () => {
    expect(filterListeners(list, { query: "npm run", hideSystem: true })[0].port).toBe(3000);
    expect(filterListeners(list, { query: "db", hideSystem: true })[0].port).toBe(5432);
  });

  it("does not turn a port prefix into a substring match on other ports", () => {
    expect(filterListeners(list, { query: "300", hideSystem: false })).toEqual([]);
  });
});
