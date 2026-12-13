// @vitest-environment jsdom
import { describe, expect, it } from "vitest";
import {
  isExternalHttpUrl,
  sanitizeHtml,
  sanitizeMermaidSvg,
  sanitizeSvg,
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
