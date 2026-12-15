/**
 * Measures how long a click or key press takes to show on screen: from the moment the browser
 * received the input to the first frame painted after it. Only slow ones are reported. Keys are
 * never recorded (they could be a password), only that a key was pressed.
 */

export interface InputLatencyOptions {
  now: () => number;
  /** Calls fn once the next frame has been painted. */
  afterPaint: (fn: () => void) => void;
  thresholdMs?: number;
  report: (r: InputLatencyReport) => void;
}

export interface InputLatencyReport {
  kind: "click" | "key";
  target: string;
  /** From input to the first painted frame. */
  totalMs: number;
  /** From input until our handler could run (the main thread was busy before it). */
  queuedMs: number;
  /** When the input happened (same clock as `now`). */
  at: number;
}

export function createInputLatency(opts: InputLatencyOptions) {
  const threshold = opts.thresholdMs ?? 200;
  const pending = { click: false, key: false };

  return {
    /** Call from a capturing pointerdown / keydown listener. */
    observe(kind: "click" | "key", eventTimeStamp: number, target: string) {
      if (pending[kind]) return; // one measurement at a time: typing fast must not stack frames
      const handled = opts.now();
      // event.timeStamp shares performance.now()'s clock; guard against engines that don't.
      const at = eventTimeStamp > 0 && eventTimeStamp <= handled ? eventTimeStamp : handled;
      pending[kind] = true;
      opts.afterPaint(() => {
        pending[kind] = false;
        const total = opts.now() - at;
        if (total >= threshold) {
          opts.report({ kind, target, totalMs: total, queuedMs: handled - at, at });
        }
      });
    },
  };
}

/**
 * A short, stable description of what was clicked: an aria-label, title, test id or a known
 * area (editor, tab, tree). Never the element's text, which may be code.
 */
export function describeTarget(el: Element | null): string {
  const parts: string[] = [];
  let area = "";
  for (let cur = el, depth = 0; cur && depth < 12; cur = cur.parentElement, depth++) {
    if (!area) {
      const cls = typeof cur.className === "string" ? cur.className : "";
      if (/\bcm-editor\b/.test(cls)) area = "editor";
      else if (/\bxterm\b/.test(cls)) area = "terminal";
      else if (cur.getAttribute("role") === "tab" || /\btab\b/.test(cls)) area = "tab";
      else if (cur.getAttribute("role") === "treeitem" || /\btree/i.test(cls)) area = "tree";
      else if (cur.getAttribute("role") === "dialog") area = "dialog";
      else if (cur.getAttribute("role") === "menu" || /\bmenu\b/.test(cls)) area = "menu";
    }
    if (parts.length === 0) {
      const label =
        cur.getAttribute("aria-label") ||
        cur.getAttribute("title") ||
        cur.getAttribute("data-testid");
      if (label) parts.push(`"${label.slice(0, 40)}"`);
    }
  }
  const tag = el ? el.tagName.toLowerCase() : "?";
  return [area || tag, ...parts].join(" ");
}
