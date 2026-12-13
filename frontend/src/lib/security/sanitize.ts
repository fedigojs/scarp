import DOMPurify from "dompurify";

// Everything rendered from project files (Markdown, SVG, PlantUML/Mermaid output) is untrusted:
// a cloned repository can contain a README.md or .svg with event handlers or `javascript:` links.
// The WebView has full access to Scarp's backend bindings (terminal, file writes), so any script
// execution there equals arbitrary command execution on the user's machine. All HTML/SVG that goes
// into `{@html}` or `innerHTML` must pass through these helpers.

const SAFE_URI =
  /^(?:(?:https?|mailto|blob):|data:image\/(?:png|jpe?g|gif|webp|avif|bmp|x-icon);|\/__scarp_media__|#|[^a-z]|[a-z0-9+.-]+(?:[^a-z0-9+.:-]|$))/i;

let hooksInstalled = false;
// Set while an icon pack SVG is sanitized: icons may only reference their own
// elements, never a file or a URL (a remote reference is a tracking pixel).
let iconMode = false;
const LOCAL_URL_REF = /^\s*url\(\s*['"]?#[^)]*\)\s*$/i;

function installHooks() {
  if (hooksInstalled) return;
  hooksInstalled = true;
  DOMPurify.addHook("afterSanitizeAttributes", (node) => {
    // Never let rendered content navigate the app window itself.
    if (node.tagName === "A") {
      node.setAttribute("rel", "noopener noreferrer");
      node.removeAttribute("target");
    }
    if (iconMode) {
      for (const { name, value } of Array.from(node.attributes)) {
        if (name === "href" || name === "xlink:href") {
          if (!value.trim().startsWith("#")) node.removeAttribute(name);
        } else if (/url\(/i.test(value) && !LOCAL_URL_REF.test(value)) {
          node.removeAttribute(name);
        }
      }
    }
    // SVG <use>/<image> may point to external or javascript: resources.
    for (const attr of ["href", "xlink:href"]) {
      const v = node.getAttribute(attr);
      if (v !== null && !SAFE_URI.test(v.trim())) {
        node.removeAttribute(attr);
      }
    }
  });
}

/** Sanitizes rendered Markdown HTML (may contain inline SVG). */
export function sanitizeHtml(html: string): string {
  if (!html) return "";
  installHooks();
  return DOMPurify.sanitize(html, {
    USE_PROFILES: { html: true, svg: true, svgFilters: true },
    ALLOWED_URI_REGEXP: SAFE_URI,
    FORBID_TAGS: [
      "style",
      "form",
      "input",
      "button",
      "textarea",
      "select",
      "iframe",
      "object",
      "embed",
      "base",
      "meta",
      "link",
    ],
    FORBID_ATTR: ["style", "formaction", "srcdoc"],
    ADD_ATTR: ["data-diag-id"],
  });
}

/** Sanitizes a standalone SVG document (diagram output or a .svg file from the project). */
export function sanitizeSvg(svg: string): string {
  if (!svg) return "";
  installHooks();
  return DOMPurify.sanitize(svg, {
    USE_PROFILES: { svg: true, svgFilters: true },
    // Diagram engines (PlantUML, Mermaid) rely on <style> blocks and style attributes for layout.
    ADD_TAGS: ["style"],
    ALLOWED_URI_REGEXP: SAFE_URI,
    FORBID_TAGS: ["foreignObject", "script", "iframe", "object", "embed"],
  });
}

/** Mermaid renders labels inside <foreignObject>; this variant keeps them but still strips scripts. */
export function sanitizeMermaidSvg(svg: string): string {
  if (!svg) return "";
  installHooks();
  return DOMPurify.sanitize(svg, {
    USE_PROFILES: { svg: true, svgFilters: true, html: true },
    ADD_TAGS: ["style", "foreignObject"],
    HTML_INTEGRATION_POINTS: { foreignobject: true },
    ALLOWED_URI_REGEXP: SAFE_URI,
    FORBID_TAGS: ["script", "iframe", "object", "embed", "form", "input", "button"],
  });
}

/**
 * Sanitizes one icon of an icon pack for inline use. Besides the usual
 * checks it drops styles, images, animation and every reference outside the
 * icon itself, prefixes element ids with `scope` (icons are inlined into one
 * document, and two packs both using id="mask" would otherwise borrow each
 * other's masks) and removes the root size so CSS decides it. Returns "" when
 * nothing usable is left.
 */
export function sanitizeIconSvg(svg: string, scope: string, grid = 24): string {
  if (!svg) return "";
  installHooks();
  iconMode = true;
  let frag: DocumentFragment | null;
  try {
    frag = DOMPurify.sanitize(svg, {
      USE_PROFILES: { svg: true, svgFilters: true },
      FORBID_TAGS: [
        "style",
        "script",
        "foreignObject",
        "image",
        "feImage",
        "a",
        "animate",
        "animateMotion",
        "animateTransform",
        "set",
        "metadata",
      ],
      FORBID_ATTR: ["style"],
      RETURN_DOM_FRAGMENT: true,
    });
  } finally {
    iconMode = false;
  }
  const root = frag?.firstElementChild;
  if (!root || root.tagName.toLowerCase() !== "svg") return "";

  const prefix = scope.replace(/[^a-zA-Z0-9_-]/g, "_");
  const ids = new Map<string, string>();
  for (const el of Array.from(root.querySelectorAll("[id]"))) {
    const next = `${prefix}-${el.id}`;
    ids.set(el.id, next);
    el.id = next;
  }
  const rewrite = (v: string) =>
    v.replace(/url\(\s*(['"]?)#([^)'"]+)\1\s*\)/g, (m, q: string, id: string) =>
      ids.has(id) ? `url(${q}#${ids.get(id)}${q})` : m,
    );
  for (const el of [root, ...Array.from(root.querySelectorAll("*"))]) {
    for (const { name, value } of Array.from(el.attributes)) {
      if ((name === "href" || name === "xlink:href") && value.startsWith("#")) {
        const id = ids.get(value.slice(1));
        if (id) el.setAttribute(name, `#${id}`);
        else el.removeAttribute(name);
      } else if (value.includes("url(")) {
        el.setAttribute(name, rewrite(value));
      }
    }
  }
  if (!root.getAttribute("viewBox")) {
    const w = parseFloat(root.getAttribute("width") ?? "") || grid;
    const h = parseFloat(root.getAttribute("height") ?? "") || grid;
    root.setAttribute("viewBox", `0 0 ${w} ${h}`);
  }
  root.removeAttribute("width");
  root.removeAttribute("height");
  root.setAttribute("aria-hidden", "true");
  root.setAttribute("focusable", "false");
  return root.outerHTML;
}

/** Returns true for URLs that are safe to hand to the OS browser. */
export function isExternalHttpUrl(url: string): boolean {
  return /^https?:\/\/[^\s]+$/i.test(url.trim());
}
