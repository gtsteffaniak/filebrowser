import { fetchJSON, fetchURL } from "./utils.ts";
import { getApiPath } from "@/utils/files/url.ts";
import type { CurrentThemePayload, SelectableThemes, ThemeDetail } from "@/types/themes.ts";

export function listSelectableThemes(signal?: AbortSignal) {
  return fetchJSON<SelectableThemes>(getApiPath("themes"), { signal });
}

export function getTheme(id: string, signal?: AbortSignal) {
  return fetchJSON<ThemeDetail>(getApiPath(`themes/${encodeURIComponent(id)}`), { signal });
}

export function createTheme(name: string, source: string) {
  return fetchJSON<ThemeDetail>(getApiPath("themes"), {
    method: "POST",
    body: JSON.stringify({ name, source }),
  });
}

export function updateTheme(id: string, name: string, source: string, expectedRevision: number) {
  return fetchJSON<ThemeDetail>(getApiPath(`themes/${encodeURIComponent(id)}`), {
    method: "PATCH",
    body: JSON.stringify({ name, source, expectedRevision }),
  });
}

export function deleteTheme(id: string, revision: number) {
  return fetchURL(getApiPath(`themes/${encodeURIComponent(id)}`, { revision: String(revision) }), {
    method: "DELETE",
  });
}

export function copyThemeToPrivate(id: string, name: string) {
  return fetchJSON<ThemeDetail>(getApiPath(`themes/${encodeURIComponent(id)}/copy`), {
    method: "POST",
    body: JSON.stringify({ name }),
  });
}

export function copyThemeToSystem(id: string, name: string, expectedSourceRevision: number) {
  return fetchJSON<ThemeDetail>(getApiPath(`admin/themes/${encodeURIComponent(id)}/copy-to-system`), {
    method: "POST",
    body: JSON.stringify({ name, expectedSourceRevision }),
  });
}

export function getCurrentTheme(signal?: AbortSignal) {
  return fetchJSON<CurrentThemePayload>(getApiPath("themes/current"), { signal });
}

export function resetTheme() {
  return fetchJSON<CurrentThemePayload>(getApiPath("themes/reset"), { method: "POST" });
}

export function validateThemeSource(source: string, signal?: AbortSignal) {
  return fetchJSON<{ ok: boolean; css?: string; error?: string; bytes?: number }>(
    getApiPath("themes/validate"),
    { method: "POST", body: JSON.stringify({ source }), signal },
  );
}

export function previewDocumentUrl() {
  return getApiPath("themes/preview-document");
}
