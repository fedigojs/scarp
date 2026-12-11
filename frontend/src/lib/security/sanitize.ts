import DOMPurify from "dompurify";

// Everything rendered from project files (Markdown, SVG, PlantUML/Mermaid output) is untrusted:
// a cloned repository can contain a README.md or .svg with event handlers or `javascript:` links.
// The WebView has full access to Scarp's backend bindings (terminal, file writes), so any script
// execution there equals arbitrary command execution on the user's machine. All HTML/SVG that goes
// into `{@html}` or `innerHTML` must pass through these helpers.

const SAFE_URI =
  /^(?:(?:https?|mailto|blob):|data:image\/(?:png|jpe?g|gif|webp|avif|bmp|x-icon);|\/__scarp_media__|#|[^a-z]|[a-z0-9+.-]+(?:[^a-z0-9+.:-]|$))/i;

let hooksInstalled = false;

function installHooks() {
  if (hooksInstalled) return;
  hooksInstalled = true;
  DOMPurify.addHook("afterSanitizeAttributes", (node) => {
    // Never let rendered content navigate the app window itself.
    if (node.tagName === "A") {
      node.setAttribute("rel", "noopener noreferrer");
      node.removeAttribute("target");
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

/** Returns true for URLs that are safe to hand to the OS browser. */
export function isExternalHttpUrl(url: string): boolean {
  return /^https?:\/\/[^\s]+$/i.test(url.trim());
}
