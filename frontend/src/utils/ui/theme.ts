import type { DarkMode } from "@/types/settings.ts";
import { globalVars } from "@/utils/config/constants.ts";

export const DARK_MODE_AUTO = "auto";
export const DARK_MODE_DARK = "dark";
export const DARK_MODE_LIGHT = "light";

const SYSTEM_DARK_QUERY = "(prefers-color-scheme: dark)";

// Booleans are legacy stored values.
type DarkModeValue = DarkMode | boolean | null | undefined;
type DarkModeName = typeof DARK_MODE_AUTO | typeof DARK_MODE_DARK | typeof DARK_MODE_LIGHT;

/**
 * Resolves the server-provided default (globalVars.darkMode) to a boolean.
 * Accepts legacy booleans as well as the "auto" / "dark" / "light" strings;
 * "auto" follows the client system preference.
 */
export function defaultDarkMode(systemDark = systemPrefersDark()): boolean {
  return resolveDarkMode(globalVars.darkMode, false, systemDark);
}

/**
 * Resolves a darkMode preference value (boolean or string) to a boolean.
 * `systemDark` lets callers pass a reactive snapshot of the system preference
 * so "auto" can re-resolve when the OS switches appearance.
 */
export function resolveDarkMode(
  value: DarkModeValue,
  fallback = false,
  systemDark = systemPrefersDark(),
): boolean {
  if (value === true || value === DARK_MODE_DARK) {
    return true;
  }
  if (value === false || value === DARK_MODE_LIGHT) {
    return false;
  }
  if (value === DARK_MODE_AUTO) {
    return systemDark;
  }
  return fallback;
}

/** Reports whether the client system currently prefers dark mode */
export function systemPrefersDark(): boolean {
  if (typeof window === "undefined" || !window.matchMedia) {
    return false;
  }
  return window.matchMedia(SYSTEM_DARK_QUERY).matches;
}

/**
 * Watches for system color-scheme changes and invokes the callback with the
 * new boolean preference. Returns a cleanup function.
 */
export function watchSystemTheme(callback: (systemDark: boolean) => void): () => void {
  if (typeof window === "undefined" || !window.matchMedia) {
    return () => {};
  }
  const mql = window.matchMedia(SYSTEM_DARK_QUERY);
  const handler = (event: MediaQueryListEvent) => callback(event.matches);
  mql.addEventListener("change", handler);
  return () => mql.removeEventListener("change", handler);
}

/** Normalizes any accepted darkMode value to the "auto" / "dark" / "light" string form */
export function normalizeDarkMode(value: DarkModeValue): DarkModeName {
  if (value === DARK_MODE_AUTO || value === DARK_MODE_DARK || value === DARK_MODE_LIGHT) {
    return value;
  }
  if (value === false) return DARK_MODE_LIGHT;
  return DARK_MODE_DARK;
}

export function syncDocumentTheme(dark: boolean): void {
  document.documentElement.classList.toggle("dark-mode", dark);
  document.documentElement.style.colorScheme = dark ? "dark" : "light";
  const meta = document.querySelector('meta[name="theme-color"]');
  if (!meta) {
    return;
  }
  const bg = getComputedStyle(document.documentElement).getPropertyValue("--background").trim();
  if (bg) {
    meta.setAttribute("content", bg);
  }
}

export function applyUserThemeCSS(css: string): void {
  const style = document.querySelector<HTMLStyleElement>("#user-selected-theme");
  if (!style) {
    return;
  }
  style.textContent = css || "";
}

export function clearUserThemeCSS(): void {
  applyUserThemeCSS("");
}

export function syncEventTheme(active: boolean): void {
  document.body.classList.toggle("halloween-theme", active);
  document.documentElement.classList.toggle("halloween-theme", active);
  const userTheme = document.querySelector<HTMLLinkElement | HTMLStyleElement>("#user-selected-theme");
  if (userTheme) {
    userTheme.disabled = active;
  }
}

// Comments, quoted https URLs and strings, matched together so that one inside another is not read on its own
const SKIPPED =
  /\/\*[\s\S]*?(?:\*\/|$)|(?<![\w-])url\([ \t\r\n\f]*(["'])https:\/\/[^"'\\ \t\r\n\f\0<>]*\1[ \t\r\n\f]*\)|"(?:[^"\\\n]|\\.)*(?:"|\\$)?|'(?:[^'\\\n]|\\.)*(?:'|\\$)?/gi;

const BLOCKED =
  /@(?:import|charset|namespace|font-face|document|-moz-document)(?![\w-]|(?!\s)[\u0080-\uffff])|(?<![\w-]|(?!\s)[\u0080-\uffff])(?:url|src|attr|expression|image|image-set|-webkit-image-set|cross-fade|-webkit-cross-fade|element|-moz-element)\(|\\/i;

export function hasBlockedThemeCss(source: string, allowUrls: boolean): boolean {
  if (source.includes("</") || source.includes("<!")) return true;
  const code = source.replace(SKIPPED, (match) => (!allowUrls && /^url/i.test(match) ? "url(" : " "));
  return BLOCKED.test(code);
}
