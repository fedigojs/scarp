import { describe, expect, it } from "vitest";
import {
  ciAgo,
  ciDuration,
  ciKind,
  DEFAULT_CI_FILTERS,
  filterPipelines,
  githubRunLink,
  isErrorLine,
  logPieces,
  mergeFirstPage,
  stepLogPlan,
  stripAnsi,
  woodpeckerLink,
  type CIFilters,
} from "../src/lib/ci/ciView";

describe("ciKind", () => {
  it("draws waiting for approval apart from running and queued", () => {
    expect(ciKind("blocked")).toBe("wait");
    expect(ciKind("running")).toBe("run");
    expect(ciKind("pending")).toBe("queued");
  });
  it("treats every failed end as a failure", () => {
    for (const s of ["failure", "error", "killed"]) expect(ciKind(s)).toBe("fail");
  });
  it("draws ends nobody has to act on as neutral", () => {
    for (const s of ["canceled", "declined", "skipped", "created", "whatever"])
      expect(ciKind(s)).toBe("off");
  });
});

describe("ciDuration", () => {
  it("counts a running step up to now", () => {
    expect(ciDuration(1000, 0, 1045)).toBe("45s");
  });
  it("formats minutes and hours", () => {
    expect(ciDuration(1000, 1185, 0)).toBe("3m 05s");
    expect(ciDuration(1000, 1000 + 3720, 0)).toBe("1h 02m");
  });
  it("shows nothing before the start", () => {
    expect(ciDuration(0, 0, 5000)).toBe("");
  });
});

describe("ciAgo", () => {
  it("rounds down to the unit", () => {
    expect(ciAgo(1000, 1030)).toBe("just now");
    expect(ciAgo(1000, 1000 + 5 * 60 + 59)).toBe("5 min ago");
    expect(ciAgo(1000, 1000 + 2 * 86400)).toBe("2 d ago");
  });
});

describe("woodpeckerLink", () => {
  it("reads the repository and pipeline from a status link", () => {
    expect(woodpeckerLink("https://CI.ksu.ks.ua/repos/2/pipeline/1157/1")).toEqual({
      origin: "https://ci.ksu.ks.ua",
      repoId: 2,
      number: 1157,
    });
    expect(woodpeckerLink("https://ci.example.org/repos/7/pipeline/40")?.number).toBe(40);
  });
  it("ignores links that are not Woodpecker pipelines", () => {
    expect(woodpeckerLink("https://github.com/o/r/actions/runs/5")).toBeNull();
    expect(woodpeckerLink("")).toBeNull();
  });
});

describe("stripAnsi", () => {
  it("removes colours and links, keeps the text", () => {
    expect(stripAnsi("\x1b[31merror\x1b[0m in \x1b]8;;file:///a\x07a.ts\x1b]8;;\x07")).toBe(
      "error in a.ts",
    );
  });
});

describe("filterPipelines", () => {
  const base = { message: "", commit: "", author: "", branch: "", deployTo: "" };
  const list = [
    {
      ...base,
      number: 447,
      status: "blocked",
      message: "fix(payroll): 2027 rates",
      commit: "5d3e33c1",
      author: "fedigojs",
      branch: "dev",
    },
    {
      ...base,
      number: 446,
      status: "success",
      message: "docs(staffing): allowances",
      commit: "83ffe4be",
      author: "voxquietam",
      branch: "staffing",
    },
    {
      ...base,
      number: 430,
      status: "failure",
      message: "Deploy",
      author: "VoxQuietam",
      branch: "staffing",
      deployTo: "staging",
    },
  ];
  const f = (o: Partial<CIFilters>): CIFilters => ({ ...DEFAULT_CI_FILTERS, ...o });

  it("finds by number, title, commit prefix, branch and target", () => {
    expect(filterPipelines(list, f({ query: "#446" }), "").map((p) => p.number)).toEqual([446]);
    expect(filterPipelines(list, f({ query: "payroll" }), "").map((p) => p.number)).toEqual([447]);
    expect(filterPipelines(list, f({ query: "83ffe" }), "").map((p) => p.number)).toEqual([446]);
    expect(filterPipelines(list, f({ query: "staging" }), "").map((p) => p.number)).toEqual([430]);
  });

  it("keeps the user's own pipelines, whatever the case of the login", () => {
    expect(filterPipelines(list, f({ mine: true }), "voxquietam").map((p) => p.number)).toEqual([
      446, 430,
    ]);
  });

  it("hides pipelines awaiting approval unless that is the status asked for", () => {
    expect(filterPipelines(list, f({ hideBlocked: true }), "").map((p) => p.number)).toEqual([
      446, 430,
    ]);
    expect(
      filterPipelines(list, f({ hideBlocked: true, status: "blocked" }), "").map((p) => p.number),
    ).toEqual([447, 446, 430]);
  });
});

describe("mergeFirstPage", () => {
  it("keeps older pages behind a refreshed first page", () => {
    const loaded = [
      { number: 10, s: "old" },
      { number: 9, s: "old" },
      { number: 8, s: "old" },
    ];
    const fresh = [
      { number: 11, s: "new" },
      { number: 10, s: "new" },
    ];
    expect(mergeFirstPage(fresh, loaded)).toEqual([
      { number: 11, s: "new" },
      { number: 10, s: "new" },
      { number: 9, s: "old" },
      { number: 8, s: "old" },
    ]);
  });
});

describe("logPieces", () => {
  it("links paths of the project, relative or under the build's checkout", () => {
    expect(logPieces("src/app.ts:3:1 error  no-unused-vars", "front")).toEqual([
      { text: "src/app.ts:3:1", path: "src/app.ts", line: 3, col: 1 },
      { text: " error  no-unused-vars" },
    ]);
    const wp = logPieces("/woodpecker/src/github.com/ksu-24/front/src/a.ts:12", "front");
    expect(wp[0]).toMatchObject({ path: "src/a.ts", line: 12 });
    const gh = logPieces("  /home/runner/work/scarp/scarp/internal/ci/x.go:7: boom", "scarp");
    expect(gh[1]).toMatchObject({ path: "internal/ci/x.go", line: 7 });
    expect(logPieces('File "app/models.py", line 40, in save', "x")[0]).toMatchObject({
      path: "app/models.py",
      line: 40,
    });
  });

  it("leaves alone what is not in the project, versions and URLs", () => {
    for (const t of [
      "/usr/lib/node/x.js:1",
      "node v20.1.0:3",
      "see https://example.org/a.js:4",
      "/app/node_modules/x/y.js:2",
    ]) {
      expect(logPieces(t, "front").every((p) => !p.path)).toBe(true);
    }
  });
});

describe("isErrorLine", () => {
  it("finds failures but not their absence", () => {
    expect(isErrorLine("--- FAIL: TestX (0.01s)")).toBe(true);
    expect(isErrorLine("npm ERR! code ELIFECYCLE")).toBe(true);
    expect(isErrorLine("src/a.ts:3:1 error x")).toBe(true);
    expect(isErrorLine("Found 0 errors.")).toBe(false);
    expect(isErrorLine("compiled successfully")).toBe(false);
  });
});

describe("githubRunLink", () => {
  it("reads the run id", () => {
    expect(githubRunLink("https://github.com/fedigojs/scarp/actions/runs/123/job/4")).toEqual({
      fullName: "fedigojs/scarp",
      id: 123,
    });
    expect(githubRunLink("https://ci.ksu.ks.ua/repos/2/pipeline/5")).toBeNull();
  });
});

describe("stepLogPlan", () => {
  // GitHub gives a job's log only once the whole job has finished. A finished step of a running
  // job was asked for its log anyway and showed "RuntimeError: GitHub gives a job's log once…".
  it("waits on GitHub while the step's job runs, even for a finished step", () => {
    const job = { state: "running" };
    for (const state of ["success", "failure", "running", "skipped"])
      expect(stepLogPlan("github", { state }, job)).toBe("wait");
  });
  // The log never loaded after the job ended: the refresh looked only for a change of the
  // step's own state, and a finished step does not change.
  it("loads on GitHub once the job has finished, so the plan changes and the log reloads", () => {
    const step = { state: "success" };
    expect(stepLogPlan("github", step, { state: "running" })).toBe("wait");
    expect(stepLogPlan("github", step, { state: "success" })).toBe("load");
    expect(stepLogPlan("github", step, { state: "failure" })).toBe("load");
  });
  it("shows nothing for a step that has not started", () => {
    expect(stepLogPlan("github", { state: "pending" }, { state: "running" })).toBe("none");
    expect(stepLogPlan("woodpecker", { state: "blocked" }, undefined)).toBe("none");
  });
  it("follows a running Woodpecker step and loads a finished one", () => {
    expect(stepLogPlan("woodpecker", { state: "running" }, { state: "running" })).toBe("follow");
    expect(stepLogPlan("woodpecker", { state: "success" }, { state: "running" })).toBe("load");
  });
});
