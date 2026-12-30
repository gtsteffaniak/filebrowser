export type ViewMode = "list" | "compact" | "normal" | "icons" | "gallery";

const cycleBases = ["list", "normal", "icons"] as const;

export function viewModeCycleIndex(mode: ViewMode) {
  if (mode === "list" || mode === "compact") return 0;
  if (mode === "normal") return 1;
  return 2;
}

export function resolveViewModeForFamily(baseMode: (typeof cycleBases)[number], gallerySize: number): ViewMode {
  if (baseMode === "list") return gallerySize <= 3 ? "compact" : "list";
  if (baseMode === "icons") return gallerySize <= 4 ? "icons" : "gallery";
  return baseMode;
}

export function cycleViewMode(current: ViewMode, gallerySize: number): ViewMode {
  const nextBase = cycleBases[(viewModeCycleIndex(current) + 1) % cycleBases.length] ?? "list";
  return resolveViewModeForFamily(nextBase, gallerySize);
}

export function viewModeIcon(mode: ViewMode) {
  if (mode === "list" || mode === "compact") return "view_list";
  if (mode === "normal") return "view_module";
  return "grid_view";
}

export function adjustViewModeForSize(mode: ViewMode, gallerySize: number): ViewMode {
  if (mode === "gallery" || mode === "icons") {
    return gallerySize <= 4 ? "icons" : "gallery";
  }
  if (mode === "list" || mode === "compact") {
    return gallerySize <= 3 ? "compact" : "list";
  }
  return mode;
}