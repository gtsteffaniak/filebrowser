import { shallowRef } from "vue";

declare global {
  interface Document {
    /** Prefixed form used by older WebKit. */
    readonly webkitFullscreenElement?: Element | null;
  }
}

/** Layout breakpoint (matches CSS `max-width: 768px` conventions). */
export const MOBILE_LAYOUT_MAX_PX = 768;

const mobileLayoutMediaQuery = `(max-width: ${MOBILE_LAYOUT_MAX_PX}px)`;

/**
 * Mobile layout flag for JS (sidebar, context menu, etc.).
 * Updated only when matchMedia crosses the breakpoint — not on every resize pixel.
 * Read via getters.isMobile().
 */
export const isMobileLayout = shallowRef(false);

export function isMobileLayoutWidth(width: number): boolean {
  return width <= MOBILE_LAYOUT_MAX_PX;
}

/** Time for the viewport to return to its size after a fullscreen exit */
const FULLSCREEN_EXIT_SETTLE_MS = 400;

let viewportListenerBound = false;
let mobileLayoutMql: MediaQueryList | null = null;
let onMobileLayoutChange: ((event: MediaQueryListEvent) => void) | null = null;
let onFullscreenChange: (() => void) | null = null;
let settleTimer: ReturnType<typeof setTimeout> | undefined;

function isLayoutHeld(): boolean {
  const fullscreenElement = document.fullscreenElement ?? document.webkitFullscreenElement;
  return Boolean(fullscreenElement) && window.matchMedia("(pointer: coarse)").matches;
}

export function initViewportLayoutListener(): void {
  if (viewportListenerBound || typeof window === "undefined") {
    return;
  }
  viewportListenerBound = true;

  mobileLayoutMql = window.matchMedia(mobileLayoutMediaQuery);
  isMobileLayout.value = mobileLayoutMql.matches;

  onMobileLayoutChange = (event) => {
    if (!isLayoutHeld() && event.matches !== isMobileLayout.value) {
      isMobileLayout.value = event.matches;
    }
  };
  mobileLayoutMql.addEventListener("change", onMobileLayoutChange);

  onFullscreenChange = () => {
    clearTimeout(settleTimer);
    if (isLayoutHeld()) {
      return;
    }
    settleTimer = setTimeout(() => {
      if (mobileLayoutMql && !isLayoutHeld() && mobileLayoutMql.matches !== isMobileLayout.value) {
        isMobileLayout.value = mobileLayoutMql.matches;
      }
    }, FULLSCREEN_EXIT_SETTLE_MS);
  };
  document.addEventListener("fullscreenchange", onFullscreenChange);
  document.addEventListener("webkitfullscreenchange", onFullscreenChange);
}

/** @internal resets listener state between unit tests */
export function resetViewportLayoutForTests(): void {
  if (mobileLayoutMql && onMobileLayoutChange) {
    mobileLayoutMql.removeEventListener("change", onMobileLayoutChange);
  }
  if (onFullscreenChange) {
    document.removeEventListener("fullscreenchange", onFullscreenChange);
    document.removeEventListener("webkitfullscreenchange", onFullscreenChange);
  }
  clearTimeout(settleTimer);
  viewportListenerBound = false;
  mobileLayoutMql = null;
  onMobileLayoutChange = null;
  onFullscreenChange = null;
}
