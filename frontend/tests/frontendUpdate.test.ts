// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from "vitest";

// An update that changes only the interface reloads the windows: unsaved edits and running
// terminal processes would be lost, so they are settled with the user first, as before quitting.
// Cancelling either must leave the app alone.

const applied: string[][] = [];
vi.mock("@wailsio/runtime", () => {
  const ok = () => Object.assign(Promise.resolve(null), { cancel: () => {} });
  return {
    Call: { ByID: () => ok() },
    CancellablePromise: Promise,
    Create: new Proxy({}, { get: () => () => (v: unknown) => v }),
    Events: { On: () => () => {}, Emit: () => {} },
  };
});
vi.mock("../bindings/scarp/internal/updater/service", async (orig) => ({
  ...(await orig<object>()),
  ApplyFrontendUpdate: async (...args: string[]) => void applied.push(args),
  DownloadAndInstallUpdate: async () => {
    throw new Error("a frontend-only update must not restart the app");
  },
}));

const { ide } = await import("../src/lib/state/ide.svelte");
type Answers = {
  askStop: () => Promise<boolean>;
  settleUnsavedFor: () => Promise<boolean>;
  runningTerminalItems: () => Promise<Array<{ projectKey: string; label: string; detail: string }>>;
};

const info = {
  currentVersion: "1.12.3",
  latestVersion: "1.12.4",
  available: true,
  frontendOnly: true,
  frontendManifestUrl: "https://github.com/fedigojs/scarp/releases/download/v1.12.4/frontend.json",
  frontendAssetUrl:
    "https://github.com/fedigojs/scarp/releases/download/v1.12.4/Scarp-frontend.tar.gz",
  checksumsUrl: "https://github.com/fedigojs/scarp/releases/download/v1.12.4/checksums.txt",
  assetUrl: "https://github.com/fedigojs/scarp/releases/download/v1.12.4/Scarp-darwin-arm64.zip",
  canSelfUpdate: true,
};

beforeEach(() => {
  applied.length = 0;
  vi.restoreAllMocks();
  ide.updateInstalling = false;
  ide.updateInfo = info as unknown as typeof ide.updateInfo;
});

describe("updating without a restart", () => {
  it.each([
    ["unsaved files: cancelled", false, true, 0],
    ["running processes: cancelled", true, false, 0],
    ["both settled", true, true, 1],
  ])("%s", async (_name, settled, stop, calls) => {
    const answers = ide as unknown as Answers;
    vi.spyOn(answers, "settleUnsavedFor").mockResolvedValue(settled);
    vi.spyOn(answers, "runningTerminalItems").mockResolvedValue([
      { projectKey: "", label: "task dev", detail: "/p" },
    ]);
    vi.spyOn(answers, "askStop").mockResolvedValue(stop);
    await ide.installAvailableUpdate();
    expect(applied).toHaveLength(calls);
    if (calls)
      expect(applied[0]).toEqual([
        info.frontendManifestUrl,
        info.frontendAssetUrl,
        info.checksumsUrl,
      ]);
  });
});
