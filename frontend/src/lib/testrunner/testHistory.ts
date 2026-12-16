// Run history of a project's tests: the last statuses and duration of every test, and a short
// list of past runs. It survives restarts (localStorage), so the tree keeps its statuses, and it
// tells a test that just broke from one that keeps failing or flips without a reason (flaky).

/** P passed, F failed, S skipped; oldest first, at most RECENT of them. */
export interface TestRecord {
  s: string;
  /** Duration of the last run, ms. */
  d: number;
  /** When it last passed (epoch ms). */
  lp?: number;
}

export interface RunRecord {
  at: number;
  passed: number;
  failed: number;
  skipped: number;
  durationMs: number;
  /** Tests that failed this run after passing the run before. */
  newFailures: number;
}

export interface TestHistory {
  tests: Record<string, TestRecord>;
  runs: RunRecord[];
}

export interface HistoryCase {
  id: string;
  parentId?: string;
  status: string;
  durationMs: number;
}

const RECENT = 10;
const MAX_RUNS = 30;

export function emptyHistory(): TestHistory {
  return { tests: {}, runs: [] };
}

function letter(status: string): string {
  return status === "passed" ? "P" : status === "failed" ? "F" : status === "skipped" ? "S" : "";
}

const RANK: Record<string, number> = { F: 3, P: 2, S: 1 };

/**
 * Adds one finished run. Results of subtests and parameter sets roll up into their tree test
 * (the worst status, the summed duration); running and unknown statuses are ignored.
 */
export function recordRun(
  h: TestHistory,
  cases: Iterable<HistoryCase>,
  at: number,
  durationMs: number,
): { history: TestHistory; newFailures: string[] } {
  const agg = new Map<string, { l: string; d: number }>();
  for (const c of cases) {
    const l = letter(c.status);
    if (!l) continue;
    const id = c.parentId || c.id;
    const prev = agg.get(id);
    if (!prev) agg.set(id, { l, d: c.durationMs });
    else agg.set(id, { l: RANK[l] > RANK[prev.l] ? l : prev.l, d: prev.d + c.durationMs });
  }
  if (agg.size === 0) return { history: h, newFailures: [] };
  const tests = { ...h.tests };
  const newFailures: string[] = [];
  const run: RunRecord = { at, passed: 0, failed: 0, skipped: 0, durationMs, newFailures: 0 };
  for (const [id, { l, d }] of agg) {
    const prev = tests[id];
    const s = ((prev?.s ?? "") + l).slice(-RECENT);
    const rec: TestRecord = { s, d, lp: l === "P" ? at : prev?.lp };
    tests[id] = rec;
    if (l === "P") run.passed++;
    else if (l === "S") run.skipped++;
    else {
      run.failed++;
      if (prev?.s.endsWith("P")) newFailures.push(id);
    }
  }
  run.newFailures = newFailures.length;
  return { history: { tests, runs: [...h.runs, run].slice(-MAX_RUNS) }, newFailures };
}

/** Drops records of tests that no longer exist (renamed or deleted). */
export function pruneHistory(h: TestHistory, known: ReadonlySet<string>): TestHistory {
  const tests: Record<string, TestRecord> = {};
  let dropped = false;
  for (const [id, r] of Object.entries(h.tests)) {
    if (known.has(id)) tests[id] = r;
    else dropped = true;
  }
  return dropped ? { tests, runs: h.runs } : h;
}

export type Mark = "new" | "flaky" | "streak" | "";

export interface TestMark {
  mark: Mark;
  /** Failed runs in a row (streak), or flips between pass and fail (flaky). */
  count: number;
}

function flips(s: string): number {
  const pf = s.replace(/S/g, "");
  let n = 0;
  for (let i = 1; i < pf.length; i++) if (pf[i] !== pf[i - 1]) n++;
  return n;
}

/**
 * What to say about a test next to its name: it broke in the last run (new), it keeps failing
 * (streak, from the second failure in a row), or it flipped between passing and failing at
 * least three times in its recent runs (flaky).
 */
export function testMark(r: TestRecord | undefined): TestMark {
  if (!r || !r.s) return { mark: "", count: 0 };
  const f = flips(r.s);
  if (f >= 3) return { mark: "flaky", count: f };
  if (r.s.endsWith("PF")) return { mark: "new", count: 1 };
  const streak = r.s.length - r.s.replace(/F+$/, "").length;
  if (streak >= 2) return { mark: "streak", count: streak };
  return { mark: "", count: 0 };
}

/** Last statuses as tree results, for tests that have not run in this session. */
export function historyResults(h: TestHistory): { id: string; filePath: string; status: string }[] {
  const out: { id: string; filePath: string; status: string }[] = [];
  for (const [id, r] of Object.entries(h.tests)) {
    const l = r.s[r.s.length - 1];
    const status = l === "P" ? "passed" : l === "F" ? "failed" : l === "S" ? "skipped" : "";
    if (status) out.push({ id, filePath: "", status });
  }
  return out;
}

/** Parses stored history, tolerating anything a different version wrote. */
export function parseHistory(raw: string | null): TestHistory {
  if (!raw) return emptyHistory();
  try {
    const v = JSON.parse(raw) as Partial<TestHistory>;
    const tests: Record<string, TestRecord> = {};
    if (v && typeof v.tests === "object" && v.tests) {
      for (const [id, r] of Object.entries(v.tests)) {
        if (r && typeof r.s === "string" && typeof r.d === "number") tests[id] = r;
      }
    }
    const runs = Array.isArray(v?.runs)
      ? v.runs.filter((r) => r && typeof r.at === "number").slice(-MAX_RUNS)
      : [];
    return { tests, runs };
  } catch {
    return emptyHistory();
  }
}
