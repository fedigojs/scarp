import { describe, expect, it } from "vitest";
import {
  applyMirror,
  buildMirror,
  encodeForwardedCall,
  FORWARDED_ACTIONS,
  freshRequest,
  MIRRORS,
  parseForwardedCall,
} from "../src/lib/state/toolWindowMirror";
import { WINDOW_TOOLS } from "../src/lib/state/toolWindows";

describe("tool window mirror", () => {
  it("carries the active project's problems to the tool window", () => {
    const main = { projectCheckSummary: "2 errors", projectCheckBusy: false, secret: "x" };
    const project = {
      info: { root: "/p/app" },
      diagnosticsByFile: { "/p/app/a.go": [{ message: "boom" }] },
      lspStatuses: {},
      commitMessage: "wip",
    };
    const json = buildMirror("problems", main, project);

    const store: Record<string, unknown> = { projectCheckSummary: "" };
    const target: Record<string, unknown> = { info: { root: "/p/app" }, diagnosticsByFile: {} };
    expect(applyMirror("problems", json, store, (r) => (r === "/p/app" ? target : null))).toBe(
      true,
    );
    expect(store.projectCheckSummary).toBe("2 errors");
    expect(target.diagnosticsByFile).toEqual(project.diagnosticsByFile);
    // Only what the tool shows crosses over.
    expect(store.secret).toBeUndefined();
    expect(target.commitMessage).toBeUndefined();
  });

  it("writes only the tool's own fields, whatever the JSON holds", () => {
    const store: Record<string, unknown> = { settings: { a: 1 } };
    const json = JSON.stringify({
      root: "",
      project: {},
      global: { settings: { a: 2 }, activity: [1] },
    });
    applyMirror("activity", json, store, () => null);
    expect(store.settings).toEqual({ a: 1 });
    expect(store.activity).toEqual([1]);
    expect(applyMirror("activity", "{broken", store, () => null)).toBe(false);
  });

  it("does not write a project the tool window does not have", () => {
    const json = JSON.stringify({ root: "/gone", project: { gitBranches: [1] }, global: {} });
    expect(applyMirror("ci", json, {}, () => undefined)).toBe(true); // nothing to write, no throw
  });
});

describe("actions forwarded from a tool window", () => {
  it("runs only listed actions in the main window", () => {
    expect(parseForwardedCall(JSON.stringify({ call: "openFileAt", args: ["/a", 3] }))).toEqual({
      call: "openFileAt",
      args: ["/a", 3],
    });
    // A message on the shared event bus must not run anything else in the main window.
    for (const call of ["resetSettings", "deleteBranch", "constructor", "__proto__", "init"]) {
      expect(parseForwardedCall(JSON.stringify({ call, args: [] }))).toBeNull();
    }
    expect(parseForwardedCall("not json")).toBeNull();
    expect(parseForwardedCall(JSON.stringify({ openFile: { path: "/a" } }))).toBeNull();
  });

  it("has a mirror for every tool that opens in its own window", () => {
    for (const tool of WINDOW_TOOLS) expect(MIRRORS[tool], tool).toBeDefined();
    expect(FORWARDED_ACTIONS.has("runProjectCheck")).toBe(true);
  });
});

describe("requests from the main window", () => {
  it("runs a request once, though the mirror arrives again", () => {
    // Docker in its own window: the user picked another host there after the main window asked
    // for one. A repeat of the same mirror must not switch the host back.
    const main = { dockerHostRequest: { host: "prod", seq: 3 }, dockerFocus: null };
    const json = buildMirror("docker", main, null);
    const win: Record<string, unknown> = {};
    let applied = 0;
    const hosts: string[] = [];
    for (let i = 0; i < 3; i++) {
      applyMirror("docker", json, win, () => null);
      const req = freshRequest(win.dockerHostRequest as { host: string; seq: number }, applied);
      if (req) {
        applied = req.seq;
        hosts.push(req.host);
      }
    }
    expect(hosts).toEqual(["prod"]);
    expect(freshRequest({ host: "", seq: 4 }, applied)?.host).toBe("");
    expect(freshRequest(null, applied)).toBeNull();
  });

  it("lets the Ports window select a port the main window asked for", () => {
    const json = buildMirror(
      "ports",
      { runSessions: [], portsFocus: { port: 8080, seq: 2 } },
      null,
    );
    const win: Record<string, unknown> = {};
    applyMirror("ports", json, win, () => null);
    expect(win.portsFocus).toEqual({ port: 8080, seq: 2 });
  });
});

describe("map fields", () => {
  it("carries test results into the tool window's own map", () => {
    const results = new Map([["pkg/TestA", { status: "pass" }]]);
    const json = buildMirror("run", { testResults: results }, null);
    const mine = new Map([["old/TestGone", { status: "fail" }]]);
    const win: Record<string, unknown> = { testResults: mine };
    applyMirror("run", json, win, () => null);
    expect(win.testResults).toBe(mine); // the same (reactive) map, refilled
    expect([...mine.entries()]).toEqual([["pkg/TestA", { status: "pass" }]]);
  });
});

describe("forwarded arguments", () => {
  it("sends a set of checked tests as a list", () => {
    // JSON turns a Set into {}: the main window got an empty selection and no test ran.
    const payload = encodeForwardedCall("setTestSelection", [new Set(["pkg/TestA", "pkg/TestB"])]);
    expect(parseForwardedCall(payload)).toEqual({
      call: "setTestSelection",
      args: [["pkg/TestA", "pkg/TestB"]],
    });
  });
});
