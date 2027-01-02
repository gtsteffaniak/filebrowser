import type { ViewMode } from "./viewModeCycle.ts";

/** Listing layout CSS variables for a fixed container width (preview iframe). */
export function listingPreviewStyles(
  viewMode: ViewMode,
  gallerySize: number,
  containerWidth: number,
): Record<string, string> {
  const size = Math.min(9, Math.max(1, gallerySize));
  const columnWidth = 250 + size * 50;
  let numColumns = 1;

  if (viewMode === "icons") {
    const containerSize = 70 + size * 15;
    numColumns = Math.max(3, Math.min(12, Math.floor(containerWidth / containerSize) || 1));
  } else if (viewMode === "gallery" || viewMode === "normal") {
    numColumns = Math.max(1, Math.floor(containerWidth / columnWidth) || 1);
  }

  const mobile = containerWidth <= 768;

  const styles: Record<string, string> = {};

  if (viewMode === "icons") {
    const baseSize = 20 + size * 15;
    const cellSize = baseSize + 30;
    styles["--icon-size"] = `${baseSize}px`;
    styles["--icon-font-size"] = `${baseSize}px`;
    styles["--icons-view-cell-size"] = `${cellSize}px`;
  } else if (viewMode === "gallery") {
    const baseCalc = 80 + size * 25;
    const extraScaling = Math.max(0, size - 5) * 15;
    const baseSize = baseCalc + extraScaling;
    const iconFontSize = (3 + size * 0.5).toFixed(2);
    styles["--icon-font-size"] = `${iconFontSize}em`;
    if (mobile) {
      const minWidth = size <= 3 ? 120 : size <= 7 ? 160 : 280;
      styles["--gallery-mobile-min-width"] = `${minWidth}px`;
      styles["--item-width"] = `${minWidth}px`;
      styles["--item-height"] = `${120 + size * 20}px`;
    } else {
      styles["--item-width"] = `${baseSize}px`;
      styles["--item-height"] = `${Math.round(baseSize * 1.2)}px`;
    }
  } else if (viewMode === "list" || viewMode === "compact") {
    const isCompact = viewMode === "compact";
    const baseHeight = isCompact ? 40 + size * 2 : 50 + size * 3;
    const iconSize = isCompact
      ? (1.35 + size * 0.1).toFixed(2)
      : (2 + size * 0.12).toFixed(2);
    const iconFontSize = isCompact
      ? (0.75 + size * 0.08).toFixed(2)
      : (1.5 + size * 0.12).toFixed(2);
    styles["--item-width"] = `calc(${(100 / numColumns).toFixed(2)}% - 1em)`;
    styles["--item-height"] = `${baseHeight}px`;
    styles["--icon-size"] = `${iconSize}em`;
    styles["--icon-font-size"] = `${iconFontSize}em`;
  } else {
    const iconSize = (3.2 + size * 0.15).toFixed(2);
    const iconFontSize = (2.2 + size * 0.12).toFixed(2);
    styles["--item-width"] = `calc(${(100 / numColumns)}% - 1em)`;
    styles["--item-height"] = "auto";
    styles["--icon-size"] = `${iconSize}em`;
    styles["--icon-font-size"] = `${iconFontSize}em`;
  }

  return styles;
}