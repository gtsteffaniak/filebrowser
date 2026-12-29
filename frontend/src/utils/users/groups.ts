import i18n from "@/i18n/index.ts";

export const MAX_GROUP_NAME_LENGTH = 128;
export const MIN_GROUP_NAME_LENGTH = 2;

// biome-ignore lint/suspicious/noControlCharactersInRegex: control characters are exactly what we reject
const CONTROL_CHARS = /[\x00-\x1f\x7f-\x9f]/;

// A single non-ASCII letter (e.g. a CJK ideograph) is a meaningful group name.
const SINGLE_CHAR_OK = /^[\u0080-\u{10FFFF}]$/u;

export type GroupNameError =
  | "groupNameRequired"
  | "groupNameTooShort"
  | "groupNameTooLong"
  | "groupNameInvalid";

/** An i18n key under the "access.*" namespace for a new group name, or null when valid. */
export function groupNameError(name: string): GroupNameError | null {
  const trimmed = (name || "").trim();
  if (!trimmed) {
    return "groupNameRequired";
  }
  const length = [...trimmed].length;
  if (length < MIN_GROUP_NAME_LENGTH && !SINGLE_CHAR_OK.test(trimmed)) {
    return "groupNameTooShort";
  }
  if (length > MAX_GROUP_NAME_LENGTH) {
    return "groupNameTooLong";
  }
  if (CONTROL_CHARS.test(trimmed)) {
    return "groupNameInvalid";
  }
  return null;
}

/** Translated validation message for a new group name, or null when valid. */
export function groupNameErrorText(name: string): string | null {
  // Literal keys for compile-time i18n validation.
  switch (groupNameError(name)) {
    case "groupNameRequired":
      return i18n.global.t("access.groupNameRequired");
    case "groupNameTooShort":
      return i18n.global.t("access.groupNameTooShort", { min: MIN_GROUP_NAME_LENGTH });
    case "groupNameTooLong":
      return i18n.global.t("access.groupNameTooLong", { max: MAX_GROUP_NAME_LENGTH });
    case "groupNameInvalid":
      return i18n.global.t("access.groupNameInvalid");
    default:
      return null;
  }
}
