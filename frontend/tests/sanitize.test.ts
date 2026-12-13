// @vitest-environment jsdom
import { describe, expect, it } from "vitest";
import {
  isExternalHttpUrl,
  sanitizeHtml,
  sanitizeMermaidSvg,
  sanitizeSvg,
  sanitizeIconSvg,
} from "../src/lib/security/sanitize";

// Markdown previews, SVG files and diagram output come from cloned repositories. Script that runs
// in the WebView can call Scarp's backend (terminal, file writes), so any of these getting
// through is code execution on the user's machine.

const payloads = [
  `<img src=x onerror="alert(1)">`,
  `<script>alert(1)</script>`,
  `<a href="javascript:alert(1)">x</a>`,
  `<a href="  JaVaScRiPt:alert(1)">x</a>`,
  `<a href="java&#x09;script:alert(1)">x</a>`,
  `<a href="data:text/html;base64,PHNjcmlwdD5hbGVydCgxKTwvc2NyaXB0Pg==">x</a>`,
  `<svg><a xlink:href="javascript:alert(1)"><text>x</text></a></svg>`,
  `<svg><use href="https://evil.example/x.svg#a"/></svg>`,
  `<svg onload="alert(1)"><circle r="1"/></svg>`,
  `<svg><animate attributeName="href" to="javascript:alert(1)"/></svg>`,
  `<iframe src="https://evil.example"></iframe>`,
  `<iframe srcdoc="<script>alert(1)</script>"></iframe>`,
  `<object data="evil.swf"></object>`,
  `<form action="https://evil.example"><button>go</button></form>`,
  `<math><mtext><table><mglyph><style><img src=x onerror=alert(1)>`,
  `<base href="https://evil.example/">`,
  `<meta http-equiv="refresh" content="0;url=https://evil.example">`,
];

/** Renders the result and reports anything that could run script or navigate the app. */
function dangers(html: string): string[] {
  const host = document.createElement("div");
  host.innerHTML = html;
  const found: string[] = [];
  for (const el of host.querySelectorAll("*")) {
    const tag = el.tagName.toLowerCase();
    if (["script", "iframe", "object", "embed", "form", "base", "meta"].includes(tag))
      found.push(tag);
    for (const a of el.getAttributeNames()) {
      const v = (el.getAttribute(a) ?? "").replace(/[\s\u0000-\u001f]/g, "").toLowerCase();
      if (a.startsWith("on")) found.push(`${tag}[${a}]`);
      if (/(href|src|action|data|to|values)$/.test(a) && /^(javascript|vbscript|data:text)/.test(v))
        found.push(`${tag}[${a}=${v}]`);
      if (/href$/.test(a) && tag === "use" && /^https?:/.test(v)) found.push(`use[${a}] external`);
    }
    if (tag === "a" && el.getAttribute("target")) found.push("a[target]");
  }
  return found;
}

describe.each([
  ["sanitizeHtml", sanitizeHtml],
  ["sanitizeSvg", sanitizeSvg],
  ["sanitizeMermaidSvg", sanitizeMermaidSvg],
])("%s", (_name, sanitize) => {
  it.each(payloads)("neutralizes %s", (p) => {
    expect(dangers(sanitize(p))).toEqual([]);
  });
});

describe("sanitizeHtml keeps normal Markdown output", () => {
  it("keeps links, images and inline SVG", () => {
    const out = sanitizeHtml(
      `<p><a href="https://example.com" target="_blank">site</a> <a href="#sec">jump</a> ` +
        `<a href="docs/a.md">rel</a> <img src="/__scarp_media__/x.png"> ` +
        `<img src="data:image/png;base64,AAAA"></p><svg><circle r="2"/></svg>`,
    );
    expect(out).toContain(`href="https://example.com"`);
    expect(out).toContain(`rel="noopener noreferrer"`);
    expect(out).not.toContain("target=");
    expect(out).toContain(`href="#sec"`);
    expect(out).toContain(`href="docs/a.md"`);
    expect(out).toContain(`src="/__scarp_media__/x.png"`);
    expect(out).toContain(`src="data:image/png;base64,AAAA"`);
    expect(out).toContain("<circle");
  });
});

describe("sanitizeMermaidSvg keeps diagram labels", () => {
  it("keeps foreignObject text but strips script inside it", () => {
    const out = sanitizeMermaidSvg(
      `<svg><foreignObject><div>Label<script>alert(1)</script><img src=x onerror=alert(1)></div></foreignObject></svg>`,
    );
    expect(out).toContain("Label");
    expect(dangers(out)).toEqual([]);
  });
});

describe("isExternalHttpUrl", () => {
  it.each([
    ["https://example.com/a?b=c", true],
    ["http://localhost:3000", true],
    ["javascript:alert(1)", false],
    ["file:///etc/passwd", false],
    ["https://example.com/a b", false],
    ["  https://example.com  ", true],
  ])("%s -> %s", (url, ok) => expect(isExternalHttpUrl(url)).toBe(ok));
});

// Icon packs come from the user's icons folder, i.e. from anywhere on the
// internet. Icons are inlined into the app's own document.
describe("sanitizeIconSvg", () => {
  it.each(payloads)("neutralizes %s", (p) => {
    expect(dangers(sanitizeIconSvg(`<svg viewBox="0 0 24 24">${p}</svg>`, "x"))).toEqual([]);
  });

  it("drops references outside the icon", () => {
    const out = sanitizeIconSvg(
      `<svg viewBox="0 0 24 24"><rect fill="url(https://t.example/p.svg#g)" width="4" height="4"/>` +
        `<use href="https://t.example/s.svg#a"/><image href="https://t.example/p.png"/>` +
        `<style>@import url(https://t.example/c.css)</style><path style="fill:url(https://t.example/x)" d="M0 0"/></svg>`,
      "x",
    );
    expect(out).not.toContain("t.example");
  });

  // Two packs both using id="k" for a mask: without scoping, every icon
  // after the first would be cut by the first icon's mask.
  it("scopes ids so inlined icons do not share masks", () => {
    const icon = (d: string) =>
      `<svg viewBox="0 0 24 24"><defs><mask id="k"><path d="${d}"/></mask></defs>` +
      `<g mask="url(#k)"><circle r="9"/></g></svg>`;
    const a = sanitizeIconSvg(icon("M1 1"), "ic-tiles-commit");
    const b = sanitizeIconSvg(icon("M2 2"), "ic-tiles-new-file");
    expect(a).toContain('id="ic-tiles-commit-k"');
    expect(a).toContain('mask="url(#ic-tiles-commit-k)"');
    expect(b).toContain('mask="url(#ic-tiles-new-file-k)"');
  });

  it("lets CSS size the icon and rejects non-SVG input", () => {
    const out = sanitizeIconSvg(`<svg width="16" height="16"><path d="M0 0"/></svg>`, "x", 16);
    expect(out).toContain('viewBox="0 0 16 16"');
    expect(out).not.toMatch(/\swidth=/);
    expect(sanitizeIconSvg(`<p>hi</p>`, "x")).toBe("");
  });
});
