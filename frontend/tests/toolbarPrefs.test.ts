import { describe, expect, it } from "vitest";
import {
  hiddenIds,
  shortLabel,
  titleGitDropZone,
  titleGitPlacement,
  titlebarLeftInset,
  withHidden,
} from "../src/lib/state/toolbarPrefs";

describe("hidden toolbar buttons", () => {
  const hidden = { gitLogRail: ["fetch"] };

  it("apply only while Customizable Toolbars is on", () => {
    expect(hiddenIds({ toolbarCustomize: false, toolbarHidden: hidden }, "gitLogRail")).toEqual([]);
    expect(hiddenIds({ toolbarCustomize: true, toolbarHidden: hidden }, "gitLogRail")).toEqual([
      "fetch",
    ]);
  });

  it("hiding and showing one button leaves the others alone", () => {
    const next = withHidden(hidden, "runRail", "clear", true);
    expect(next).toEqual({ gitLogRail: ["fetch"], runRail: ["clear"] });
    expect(hidden).toEqual({ gitLogRail: ["fetch"] }); // not mutated
    expect(withHidden(next, "gitLogRail", "fetch", false)).toEqual({ runRail: ["clear"] });
    expect(withHidden(next, "runRail", "clear", true)).toEqual(next); // no repeat
  });

  it("names buttons by their tooltip without the shortcut or the explanation", () => {
    expect(shortLabel("Navigate Back (⌘[)")).toBe("Navigate Back");
    expect(shortLabel("Update Project — Fetch + Rebase (⌘T)")).toBe("Update Project");
    expect(shortLabel("Docker: Containers & Images, Local or Remote SSH (Cmd+8)")).toBe("Docker");
    expect(shortLabel("Commit... (⌘K)")).toBe("Commit...");
  });
});

describe("title bar Git buttons", () => {
  it("stay on the left while customization is off, whatever was saved", () => {
    expect(titleGitPlacement({ toolbarCustomize: false, titleGitPlacement: "center" })).toBe(
      "left",
    );
    expect(titleGitPlacement({ toolbarCustomize: true, titleGitPlacement: "center" })).toBe(
      "center",
    );
    expect(titleGitPlacement({ toolbarCustomize: true, titleGitPlacement: "bogus" })).toBe("left");
  });

  it("move to the center only when dropped over the middle of the window", () => {
    expect(titleGitDropZone(700, 1400, "left")).toBe("center");
    expect(titleGitDropZone(400, 1400, "left")).toBeNull();
    expect(titleGitDropZone(1100, 1400, "left")).toBeNull();
    expect(titleGitDropZone(300, 1400, "center")).toBe("left");
    expect(titleGitDropZone(700, 1400, "center")).toBeNull();
  });
});

describe("title bar inset", () => {
  // Full screen hides the macOS traffic lights; the title bar used to keep their 76 px anyway.
  it("leaves room for the traffic lights only when macOS shows them", () => {
    expect(titlebarLeftInset(true, false)).toBe(76);
    expect(titlebarLeftInset(true, true)).toBe(10);
    expect(titlebarLeftInset(false, false)).toBe(10);
  });
});
