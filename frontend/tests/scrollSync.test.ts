import { describe, expect, it } from "vitest";

import { createScrollSync, type ScrollPane } from "../src/lib/editor/scrollSync";

// A scroll container that behaves like the browser: scrollTop is clamped and
// rounded to whole pixels, and a change fires one scroll event on the next frame.
class FakePane implements ScrollPane {
  private top = 0;
  constructor(
    private queue: FakePane[],
    readonly scrollHeight: number,
    readonly clientHeight = 600,
  ) {}
  get scrollTop() {
    return this.top;
  }
  set scrollTop(v: number) {
    const next = Math.round(Math.min(Math.max(0, v), this.scrollHeight - this.clientHeight));
    if (next === this.top) return;
    this.top = next;
    if (!this.queue.includes(this)) this.queue.push(this);
  }
}

function setup(heights: number[], enabled = () => true) {
  const queue: FakePane[] = [];
  const panes = heights.map((h) => new FakePane(queue, h));
  const sync = createScrollSync(enabled);
  // One animation frame: deliver the scroll events queued so far.
  const frame = () => {
    const batch = queue.splice(0);
    for (const p of batch) sync.onScroll(p, panes);
  };
  const settle = () => {
    for (let i = 0; i < 50 && queue.length > 0; i++) frame();
    return queue.length === 0;
  };
  return { panes, sync, frame, settle };
}

describe("3-way merge scroll sync", () => {
  it("does not move the pane the user scrolled when the others echo back", () => {
    // Target / Result / Commit of different lengths, so the follow is by ratio and
    // rounding makes the way back differ from the way there. The echo used to be
    // taken as a new user scroll: the user's pane was moved back and forth on its
    // own and the panes kept jittering after the user stopped.
    const { panes, frame, settle } = setup([20_000, 20_700, 19_400]);
    const [, result] = panes;
    for (const top of [137, 911, 2_453, 5_007, 7_771]) {
      result.scrollTop = top;
      frame();
      expect(result.scrollTop).toBe(top);
    }
    expect(settle()).toBe(true);
    expect(result.scrollTop).toBe(7_771);
  });

  it("keeps the other panes following the pane being scrolled", () => {
    const { panes, settle } = setup([20_000, 20_050, 20_010]);
    const [ours, result, theirs] = panes;
    theirs.scrollTop = 3_000;
    expect(settle()).toBe(true);
    expect(ours.scrollTop).toBe(3_000);
    expect(result.scrollTop).toBe(3_000);
  });

  it("lets the user take over a pane that is still waiting for its echo", () => {
    const { panes, frame, settle } = setup([20_000, 20_000, 20_000]);
    const [ours, result, theirs] = panes;
    ours.scrollTop = 1_000;
    frame(); // result and theirs are set to 1000, their echoes are pending
    result.scrollTop = 4_000; // the user scrolls Result before the echo arrives
    expect(settle()).toBe(true);
    expect(ours.scrollTop).toBe(4_000);
    expect(theirs.scrollTop).toBe(4_000);
  });

  it("moves panes to a hunk without the others pulling them back", () => {
    // Jumping to a conflict puts each pane at its own line; the echoes of those
    // jumps must not re-sync the panes to one of them.
    const { panes, sync, settle } = setup([20_000, 30_000, 25_000]);
    const [ours, result, theirs] = panes;
    sync.setScrollTop(ours, 1_200);
    sync.setScrollTop(result, 2_900);
    sync.setScrollTop(theirs, 2_100);
    expect(settle()).toBe(true);
    expect([ours.scrollTop, result.scrollTop, theirs.scrollTop]).toEqual([1_200, 2_900, 2_100]);
  });

  it("does nothing when sync is off", () => {
    const { panes, settle } = setup([20_000, 20_000, 20_000], () => false);
    const [ours, result, theirs] = panes;
    result.scrollTop = 2_000;
    expect(settle()).toBe(true);
    expect([ours.scrollTop, theirs.scrollTop]).toEqual([0, 0]);
  });
});
