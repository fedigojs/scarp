import { describe, expect, it } from "vitest";
import { destructiveReason } from "../src/lib/database/review";

describe("console statement review", () => {
  it("asks when the check itself fails instead of running unasked", async () => {
    const reason = await destructiveReason("DELETE FROM users", () =>
      Promise.reject(new Error("backend gone")),
    );
    expect(reason).toContain("could not check");
  });

  it("passes the reason through and stays quiet for harmless statements", async () => {
    expect(await destructiveReason("DROP TABLE t", async () => "DROP TABLE deletes it.")).toBe(
      "DROP TABLE deletes it.",
    );
    expect(await destructiveReason("SELECT 1", async () => "")).toBe("");
  });
});
