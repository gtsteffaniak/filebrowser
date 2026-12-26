/**
 * True when a keyboard event originated in a field where Enter is text
 * entry (or value selection) rather than a prompt-confirm shortcut:
 * a text-like `<input>`, `<textarea>`, `<select>`, or contenteditable
 * element. Non-text inputs (checkbox, radio, button, range, ...) are
 * not treated as editable, so Enter can still activate them.
 */
const TEXT_LIKE_INPUT_TYPES = new Set([
  "",
  "text",
  "search",
  "email",
  "password",
  "url",
  "tel",
  "number",
  "date",
  "month",
  "week",
  "time",
  "datetime-local",
]);

export function isEditableTarget(target: EventTarget | null): boolean {
  const el = target as HTMLElement | null;
  if (!el || typeof el.tagName !== "string") {
    return false;
  }

  if (el.isContentEditable) {
    return true;
  }
  // Fall back to the attribute (jsdom does not implement isContentEditable,
  // and this also covers descendants of an editable element).
  const editableAncestor = el.closest?.("[contenteditable]");
  if (editableAncestor && editableAncestor.getAttribute("contenteditable")?.toLowerCase() !== "false") {
    return true;
  }

  switch (el.tagName.toLowerCase()) {
    case "textarea":
    case "select":
      return true;
    case "input": {
      const input = el as HTMLInputElement;
      return TEXT_LIKE_INPUT_TYPES.has((input.type || "").toLowerCase());
    }
    default:
      return false;
  }
}
