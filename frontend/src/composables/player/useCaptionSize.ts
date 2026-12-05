import type { useI18n } from "@/i18n/index.ts";
import type { CaptionSize } from "./playerStorage.ts";

interface CaptionSizeOptions {
  getContainer: () => HTMLElement | null;
  getSize: () => CaptionSize;
}

const CAPTION_FONT_SIZES: Record<CaptionSize, string> = {
  small: "max(16px, 2.5vmin)",
  medium: "max(24px, 4vmin)",
  large: "max(32px, 5vmin)",
  xlarge: "max(40px, 5.5vmin)",
};

export function getCaptionSizeLabel(size: CaptionSize, t: ReturnType<typeof useI18n>["t"]): string {
  switch (size) {
    case "small":
      return t("player.captionSizeSmall");
    case "large":
      return t("player.captionSizeLarge");
    case "xlarge":
      return t("player.captionSizeXLarge");
    default:
      return t("player.captionSizeMedium");
  }
}

/** Caption size CSS variable on the player container, that the captions overlay reads */
export function useCaptionSize({ getContainer, getSize }: CaptionSizeOptions) {
  function applyCaptionSize(): void {
    getContainer()?.style.setProperty("--fb-captions-font-size", CAPTION_FONT_SIZES[getSize()]);
  }

  return { applyCaptionSize };
}
