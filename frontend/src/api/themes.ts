import { fetchJSON, fetchURL } from "./utils.ts";
import { getApiPath } from "@/utils/files/url.ts";
import type { CurrentThemePayload, SelectableThemes, ThemeDetail } from "@/types/themes.ts";

export function listSelectableThemes(signal?: AbortSignal) {
  return fetchJSON<SelectableThemes>(getApiPath("themes"), { signal });
}

export function getTheme(id: string, signal?: AbortSignal) {
  return fetchJSON<ThemeDetail>(getApiPath("themes", { id }), { signal });
}

export function createTheme(name: string, source: string) {
  return fetchJSON<ThemeDetail>(getApiPath("themes"), {
    method: "POST",
    body: JSON.stringify({ name, source }),
  });
}

export function updateTheme(id: string, name: string, source: string, expectedRevision: number) {
  return fetchJSON<ThemeDetail>(getApiPath("themes", { id }), {
    method: "PATCH",
    body: JSON.stringify({ name, source, expectedRevision }),
  });
}

export function deleteTheme(id: string, revision: number) {
  return fetchURL(getApiPath("themes", { id, revision: String(revision) }), {
    method: "DELETE",
  });
}

export function copyThemeToPrivate(id: string, name: string) {
  return fetchJSON<ThemeDetail>(getApiPath("themes/copy", { id }), {
    method: "POST",
    body: JSON.stringify({ name }),
  });
}

export function copyThemeToSystem(id: string, name: string, expectedSourceRevision: number) {
  return fetchJSON<ThemeDetail>(getApiPath("themes/copy/system", { id }), {
    method: "POST",
    body: JSON.stringify({ name, expectedSourceRevision }),
  });
}

export function getCurrentTheme(hash = "", signal?: AbortSignal) {
  const isPublic = Boolean(hash);
  return fetchJSON<CurrentThemePayload>(
    getApiPath("themes/current", hash ? { hash } : {}, false, isPublic),
    { signal },
  );
}

export function resetTheme() {
  return fetchJSON<CurrentThemePayload & { selection: string }>(getApiPath("themes/reset"), { method: "POST" });
}

export function previewDocumentUrl(systemThemeId = "") {
  return getApiPath("themes/preview-document", { id: systemThemeId });
}
