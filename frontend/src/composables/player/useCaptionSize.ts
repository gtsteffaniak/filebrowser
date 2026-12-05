import type { CaptionSize } from "./playerStorage.ts";

interface CaptionSizeOptions {
  getContainer: () => HTMLElement | null;
  getSize: () => CaptionSize;
}

// percentages in `::cue` are relative to a size the browser computes
const CAPTION_FONT_SIZES: Record<CaptionSize, string> = {
  small: "max(16px, 2.5vmin)",
  medium: "max(24px, 4vmin)",
  large: "max(32px, 5vmin)",
  xlarge: "max(40px, 5.5vmin)",
};

/** Caption size CSS variable on the player container, that `video::cue` reads */
export function useCaptionSize({ getContainer, getSize }: CaptionSizeOptions) {
  function applyCaptionSize(): void {
    getContainer()?.style.setProperty("--fb-captions-font-size", CAPTION_FONT_SIZES[getSize()]);
  }

  return { applyCaptionSize };
}
