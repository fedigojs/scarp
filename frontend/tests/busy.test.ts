import { describe, expect, it } from "vitest";
import { BusyCounts, LatestCall, type Cancellable } from "../src/lib/state/busy";

describe("BusyCounts", () => {
  it("keeps a project busy until every overlapping operation ends", () => {
    const b = new BusyCounts();
    b.begin("/a");
    b.begin("/a");
    b.end("/a");
    // With a single boolean, the first operation to finish re-enabled the buttons while the
    // second was still running.
    expect(b.busy("/a")).toBe(true);
    b.end("/a");
    expect(b.busy("/a")).toBe(false);
  });

  it("does not block other projects", () => {
    const b = new BusyCounts();
    b.begin("/a");
    expect(b.busy("/b")).toBe(false);
    expect(b.busy("/a")).toBe(true);
  });

  it("never goes negative", () => {
    const b = new BusyCounts();
    b.end("/a");
    b.begin("/a");
    expect(b.busy("/a")).toBe(true);
  });
});

function deferred<T>() {
  let resolve!: (v: T) => void;
  let reject!: (e: unknown) => void;
  let cancelled = false;
  const p = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  }) as Promise<T> & Cancellable<T>;
  p.cancel = () => {
    cancelled = true;
    reject(new Error("cancelled"));
  };
  return { p, resolve, wasCancelled: () => cancelled };
}

describe("LatestCall", () => {
  it("drops an older answer that arrives after a newer one and cancels it", async () => {
    const lc = new LatestCall();
    const slow = deferred<string>();
    const fast = deferred<string>();
    const first = lc.run(() => slow.p);
    const second = lc.run(() => fast.p);
    fast.resolve("new");
    slow.resolve("old");
    expect(await second).toEqual({ stale: false, value: "new" });
    expect(await first).toEqual({ stale: true });
    expect(slow.wasCancelled()).toBe(true);
  });

  it("passes real errors of the newest call through", async () => {
    const lc = new LatestCall();
    const failing = Promise.reject(new Error("bad regex")) as Cancellable<string>;
    await expect(lc.run(() => failing)).rejects.toThrow("bad regex");
  });
});
