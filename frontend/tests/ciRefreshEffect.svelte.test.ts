// @vitest-environment jsdom
import { describe, expect, it, vi } from "vitest";
import { flushSync, tick } from "svelte";

// Opening the CI panel hung the UI for a project without CI: the panel's effect started polling,
// which read pipelines (for the poll interval) and, once the project was known, synchronously
// reset them to a new [] on each refresh, so the effect re-ran until Svelte gave up
// (effect_update_depth_exceeded).

const Project = vi.fn(async () => ({ found: false }));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} } }));
vi.mock("../bindings/scarp/internal/ci/service", () => ({
  Project: (...a: unknown[]) => Project(...(a as [])),
  ListServers: async () => [],
  Pipelines: async () => [],
  Deployments: async () => [],
}));
vi.mock("../src/lib/state/ide.svelte", () => ({
  ide: {
    activeProject: { info: { root: "/proj" } },
    gitDirOf: (p: { info: { root: string } }) => p.info.root,
    gitStatus: null,
    cleanErr: (e: unknown) => String(e),
    notify: () => {},
  },
}));
vi.mock("../src/lib/state/confirm.svelte", () => ({ confirmDelete: async () => true }));

const { ci } = await import("../src/lib/ci/ci.svelte");

describe("CI panel polling started from an effect", () => {
  it("does not make the effect depend on the state it changes", async () => {
    let runs = 0;
    const stop = $effect.root(() => {
      $effect(() => {
        runs++;
        return ci.startPolling();
      });
    });
    try {
      flushSync();
      for (let i = 0; i < 5; i++) await tick();
      flushSync();
    } finally {
      stop();
    }
    expect(Project).toHaveBeenCalledTimes(1);
    expect(runs).toBe(1);
  });
});
