/**
 * The macOS web view autocorrects and capitalizes what is typed into text fields: a container
 * filter "scarp-test" became "Scarp-test" and matched nothing. Names, paths, commands and
 * filters are typed everywhere in Scarp, so text fields get autocorrection and
 * auto-capitalization off when they are focused (a field that sets `autocorrect` itself keeps
 * its choice). Single-line fields also lose the spell-check underline.
 */

const TEXT_INPUT_TYPES = new Set(["", "text", "search", "url", "email", "tel"]);

export function disableAutocorrect(el: EventTarget | null) {
  const tag = (el as Element | null)?.tagName;
  if (tag !== "INPUT" && tag !== "TEXTAREA") return;
  const field = el as HTMLInputElement | HTMLTextAreaElement;
  if (tag === "INPUT" && !TEXT_INPUT_TYPES.has((field.getAttribute("type") ?? "").toLowerCase())) {
    return;
  }
  if (field.hasAttribute("autocorrect")) return;
  field.setAttribute("autocorrect", "off");
  field.setAttribute("autocapitalize", "off");
  if (tag === "INPUT" && !field.hasAttribute("spellcheck"))
    field.setAttribute("spellcheck", "false");
}

/** Applies disableAutocorrect to every field that gets focus in doc. */
export function installNoAutocorrect(doc: Document) {
  doc.addEventListener("focusin", (e) => disableAutocorrect(e.target), true);
}
