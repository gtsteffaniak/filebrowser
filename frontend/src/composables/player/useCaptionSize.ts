import { CAPTION_SIZE_IDS, getStoredCaptionSize } from "./playerStorage.ts";

interface CaptionSizeOptions {
  getContainer: () => HTMLElement | null;
}

/** Caption size class on the player container */
export function useCaptionSize({ getContainer }: CaptionSizeOptions) {
  function applyCaptionSizeClass(): void {
    const el = getContainer();
    if (!el) {
      return;
    }
    for (const id of CAPTION_SIZE_IDS) {
      el.classList.remove(`caption-size--${id}`);
    }
    el.classList.add(`caption-size--${getStoredCaptionSize()}`);
  }

  return { applyCaptionSizeClass };
}
