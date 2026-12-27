import { beforeEach, describe, expect, it, vi } from "vitest";
import { getters, normalizePreferencePath } from "./getters.ts";
import { mutations } from "./mutations.ts";
import { state } from "./state.ts";
import type { FileListItem, ReqObject, RouteObject } from "./types.ts";

vi.mock("@/api/viewToken.js", () => ({
  setActiveViewGrantScope: vi.fn(),
}));

describe("per-folder sort order (#3600)", () => {
  beforeEach(() => {
    localStorage.clear();
    state.displayPreferences = {};
    state.sources.current = "main";
    state.user = {
      ...state.user,
      username: "alice",
      showTypeColumn: false,
      showCreationDateColumn: false,
    };
    state.pickerSorting = null;
    state.route = {
      name: "Files",
      path: "/files/main/photos",
      params: {},
      query: {},
    } as RouteObject;
    state.req = {
      type: "directory",
      source: "main",
      path: "/photos",
      items: [],
    } as unknown as ReqObject;
  });

  it("keeps custom folder sorting scoped to that folder", () => {
    mutations.updateListingSortConfig({ field: "modified", asc: false });

    expect(getters.sorting()).toEqual({ by: "modified", asc: false });

    // Navigating to another folder without a saved preference uses the name-ascending default.
    state.route = { ...state.route, path: "/files/main/documents" };
    expect(getters.sorting()).toEqual({ by: "name", asc: true });

    // Navigating back to /photos restores its custom sorting.
    state.route = { ...state.route, path: "/files/main/photos" };
    expect(getters.sorting()).toEqual({ by: "modified", asc: false });
  });

  it("defaults to name ascending and ignores any legacy user.sorting value", () => {
    (state.user as unknown as { sorting?: { by: string; asc: boolean } }).sorting = {
      by: "size",
      asc: false,
    };

    expect(getters.sorting()).toEqual({ by: "name", asc: true });
    expect(getters.sortingFor("main", "/files/main/photos")).toEqual({ by: "name", asc: true });

    mutations.updateListingSortConfig({ field: "modified", asc: false });
    expect(getters.sorting()).toEqual({ by: "modified", asc: false });
  });

  it("does not fall back to a global sort when there is no valid source or path", () => {
    state.route = { ...state.route, path: "" };
    mutations.updateListingSortConfig({ field: "modified", asc: false });

    expect(state.displayPreferences).toEqual({});
    expect(getters.sorting()).toEqual({ by: "name", asc: true });

    state.sources.current = "";
    state.route = { ...state.route, path: "/files/main/photos" };
    mutations.updateListingSortConfig({ field: "size", asc: false });

    expect(state.displayPreferences).toEqual({});
    expect(getters.sorting()).toEqual({ by: "name", asc: true });
  });

  it("matches folder preferences regardless of trailing slash and when viewing a file inside the folder", () => {
    mutations.updateListingSortConfig({ field: "size", asc: false });

    state.route = { ...state.route, path: "/files/main/photos/" };
    expect(getters.sorting()).toEqual({ by: "size", asc: false });

    state.route = { ...state.route, path: "/files/main/photos/sunset.jpg" };
    state.req = {
      ...state.req,
      type: "image",
      path: "/photos/sunset.jpg",
    } as unknown as ReqObject;
    expect(getters.sorting()).toEqual({ by: "size", asc: false });
  });

  it("falls back to name while preserving direction when the saved column is hidden", () => {
    state.displayPreferences = {
      main: {
        "/files/main/photos": { sorting: { by: "kind", asc: false } },
        "/files/main/documents": { sorting: { by: "created", asc: false } },
      },
    };

    expect(getters.sortingFor("main", "/files/main/photos")).toEqual({ by: "name", asc: false });
    expect(getters.sortingFor("main", "/files/main/documents")).toEqual({ by: "name", asc: false });

    state.route = { ...state.route, path: "/files/main/photos" };
    expect(getters.sorting()).toEqual({ by: "name", asc: false });

    state.user = { ...state.user, showTypeColumn: true, showCreationDateColumn: true };
    expect(getters.sortingFor("main", "/files/main/photos")).toEqual({ by: "kind", asc: false });
    expect(getters.sortingFor("main", "/files/main/documents")).toEqual({ by: "created", asc: false });
  });

  it("sorts replaceRequest items using the target directory preference even when leaving a file view", () => {
    mutations.updateListingSortConfig({ field: "modified", asc: false });

    // Leave from a file preview in /photos into /documents (default name asc).
    state.req = {
      ...state.req,
      type: "image",
      path: "/photos/sunset.jpg",
    } as unknown as ReqObject;
    state.route = { ...state.route, path: "/files/main/documents" };

    const items: FileListItem[] = [
      { name: "b.txt", type: "text", modified: "2026-12-15T12:00:00Z", size: 10 } as FileListItem,
      { name: "a.txt", type: "text", modified: "2026-12-10T12:00:00Z", size: 20 } as FileListItem,
    ];
    mutations.replaceRequest({
      type: "directory",
      source: "main",
      path: "/documents",
      items,
    } as unknown as ReqObject);

    expect(state.req.items.map((i) => i.name)).toEqual(["a.txt", "b.txt"]);

    // Navigate from file preview back into /photos (saved modified desc).
    state.req = {
      ...state.req,
      type: "text",
      path: "/documents/a.txt",
    } as unknown as ReqObject;
    state.route = { ...state.route, path: "/files/main/photos" };
    mutations.replaceRequest({
      type: "directory",
      source: "main",
      path: "/photos",
      items: [...items],
    } as unknown as ReqObject);

    expect(state.req.items.map((i) => i.name)).toEqual(["b.txt", "a.txt"]);
  });

  it("persists per-folder sorting to localStorage and reads legacy trailing-slash entries", () => {
    expect(normalizePreferencePath("/")).toBe("/");
    expect(normalizePreferencePath("/files/main/backups/")).toBe("/files/main/backups");

    state.displayPreferences = {
      main: {
        "/files/main/legacy/": { sorting: { by: "modified", asc: false }, viewMode: "list" },
      },
    };
    state.route = { ...state.route, path: "/files/main/legacy" };
    expect(getters.sorting()).toEqual({ by: "modified", asc: false });

    mutations.updateListingSortConfig({ field: "size", asc: true });
    const stored = JSON.parse(localStorage.getItem("displayPreferences") || "{}");
    expect(stored.alice.main["/files/main/legacy"]).toEqual({
      sorting: { by: "size", asc: true },
      viewMode: "list",
    });
  });

  it("merges legacy trailing-slash fields with normalized entries on read", () => {
    state.displayPreferences = {
      main: {
        "/files/main/photos": { viewMode: "list" },
        "/files/main/photos/": { sorting: { by: "modified", asc: false } },
      },
    };

    expect(getters.displayPreferenceFor("main", "/files/main/photos/")).toEqual({
      viewMode: "list",
      sorting: { by: "modified", asc: false },
    });
    expect(getters.displayPreferenceFor("main", "/files/main/photos")).toEqual({
      viewMode: "list",
      sorting: { by: "modified", asc: false },
    });
    expect(getters.sortingFor("main", "/files/main/photos/")).toEqual({ by: "modified", asc: false });

    state.route = { ...state.route, path: "/files/main/photos/" };
    expect(getters.sorting()).toEqual({ by: "modified", asc: false });

    state.route = { ...state.route, path: "/files/main/photos" };
    expect(getters.sorting()).toEqual({ by: "modified", asc: false });
  });

  it("prefers normalized fields over legacy trailing-slash fields on read", () => {
    state.displayPreferences = {
      main: {
        "/files/main/photos": { viewMode: "gallery" },
        "/files/main/photos/": { viewMode: "list", sorting: { by: "modified", asc: false } },
      },
    };

    expect(getters.displayPreferenceFor("main", "/files/main/photos/")).toEqual({
      viewMode: "gallery",
      sorting: { by: "modified", asc: false },
    });

    state.route = { ...state.route, path: "/files/main/photos/" };
    expect(getters.viewMode()).toBe("gallery");
    expect(getters.sorting()).toEqual({ by: "modified", asc: false });
  });

  it("keeps legacy trailing-slash fields when writing a normalized preference", () => {
    state.displayPreferences = {
      main: {
        "/files/main/photos/": { sorting: { by: "modified", asc: false }, viewMode: "list" },
      },
    };
    state.route = { ...state.route, path: "/files/main/photos" };

    mutations.updateDisplayPreferences({ sorting: { by: "size", asc: true } });

    expect(getters.displayPreferenceFor("main", "/files/main/photos")).toEqual({
      sorting: { by: "size", asc: true },
      viewMode: "list",
    });
    const stored = JSON.parse(localStorage.getItem("displayPreferences") || "{}");
    expect(stored.alice.main["/files/main/photos"]).toEqual({
      sorting: { by: "size", asc: true },
      viewMode: "list",
    });
  });

  it("keeps existing normalized fields over legacy fields when writing", () => {
    state.displayPreferences = {
      main: {
        "/files/main/photos": { viewMode: "gallery", sorting: { by: "name", asc: false } },
        "/files/main/photos/": { viewMode: "list", sorting: { by: "modified", asc: false } },
      },
    };
    state.route = { ...state.route, path: "/files/main/photos/" };

    mutations.updateDisplayPreferences({ viewMode: "list" });

    expect(getters.displayPreferenceFor("main", "/files/main/photos")).toEqual({
      viewMode: "list",
      sorting: { by: "name", asc: false },
    });
  });
});
