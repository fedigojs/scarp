import { describe, expect, it } from "vitest";
import { canAutoSave, settleUnsavedTabs, type UnsavedTab } from "../src/lib/state/unsaved";

type Tab = UnsavedTab & { name: string };

function tab(name: string, over: Partial<Tab> = {}): Tab {
  return { name, dirty: true, isBinary: false, externalChange: false, ...over };
}

function run(tabs: Tab[], autoSave: boolean, saveOk = true, answer = true) {
  const saved: string[] = [];
  const asked: string[][] = [];
  const result = settleUnsavedTabs(tabs, {
    autoSave,
    save: async (t) => {
      saved.push(t.name);
      if (saveOk) t.dirty = false;
      return saveOk;
    },
    confirmDiscard: async (left) => {
      asked.push(left.map((t) => t.name));
      return answer;
    },
  });
  return { result, saved, asked };
}

describe("auto-save", () => {
  it("never overwrites a file that changed on disk while the tab had edits", () => {
    expect(canAutoSave(tab("a.ts", { externalChange: true }))).toBe(false);
  });
  it("never writes SSH files", () => {
    expect(canAutoSave(tab("nginx.conf", { remoteHost: "prod" }))).toBe(false);
  });
  it("writes ordinary dirty local tabs", () => {
    expect(canAutoSave(tab("a.ts"))).toBe(true);
    expect(canAutoSave(tab("a.ts", { dirty: false }))).toBe(false);
  });
});

describe("closing tabs with unsaved changes", () => {
  it("saves local tabs with auto-save on and closes without asking", async () => {
    const r = run([tab("a.ts"), tab("b.ts", { dirty: false })], true);
    expect(await r.result).toBe(true);
    expect(r.saved).toEqual(["a.ts"]);
    expect(r.asked).toEqual([]);
  });

  it("asks before dropping edits when auto-save is off", async () => {
    const r = run([tab("a.ts")], false, true, false);
    expect(await r.result).toBe(false);
    expect(r.saved).toEqual([]);
    expect(r.asked).toEqual([["a.ts"]]);
  });

  it("asks for SSH tabs and for files changed on disk even with auto-save on", async () => {
    const r = run(
      [
        tab("local.ts"),
        tab("app.py", { remoteHost: "prod" }),
        tab("x.ts", { externalChange: true }),
      ],
      true,
    );
    expect(await r.result).toBe(true);
    expect(r.saved).toEqual(["local.ts"]);
    expect(r.asked).toEqual([["app.py", "x.ts"]]);
  });

  it("asks when the save failed instead of closing the tab", async () => {
    const r = run([tab("readonly.ts")], true, false, false);
    expect(await r.result).toBe(false);
    expect(r.asked).toEqual([["readonly.ts"]]);
  });
});
