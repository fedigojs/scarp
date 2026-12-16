// @vitest-environment jsdom
import { describe, expect, it } from "vitest";
import { installNoAutocorrect } from "../src/lib/ui/noAutocorrect";

// macOS autocorrect turned the container filter "scarp-test" into "Scarp-test".
describe("installNoAutocorrect", () => {
  installNoAutocorrect(document);

  function focused(html: string): HTMLElement {
    document.body.innerHTML = html;
    const el = document.body.firstElementChild as HTMLElement;
    el.focus();
    return el;
  }

  it("turns autocorrect and capitalization off in text fields", () => {
    const input = focused(`<input placeholder="Filter containers">`);
    expect(input.getAttribute("autocorrect")).toBe("off");
    expect(input.getAttribute("autocapitalize")).toBe("off");
    expect(input.getAttribute("spellcheck")).toBe("false");
    const area = focused(`<textarea></textarea>`);
    expect(area.getAttribute("autocorrect")).toBe("off");
    expect(area.hasAttribute("spellcheck")).toBe(false); // a commit message keeps spell check
  });

  it("keeps a field's own choice and leaves non-text inputs alone", () => {
    expect(focused(`<input autocorrect="on">`).getAttribute("autocapitalize")).toBeNull();
    expect(focused(`<input type="checkbox">`).hasAttribute("autocorrect")).toBe(false);
  });
});
