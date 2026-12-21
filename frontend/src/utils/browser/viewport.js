import { shallowRef } from "vue";

/** Layout breakpoint (matches CSS `max-width: 768px` conventions). */
export const MOBILE_LAYOUT_MAX_PX = 768;

const mobileLayoutMediaQuery = `(max-width: ${MOBILE_LAYOUT_MAX_PX}px)`;

/**
 * Mobile layout flag for JS (sidebar, context menu, etc.).
 * Updated only when matchMedia crosses the breakpoint — not on every resize pixel.
 * Read via getters.isMobile().
 */
export const isMobileLayout = shallowRef(false);

export function isMobileLayoutWidth(width) {
  return width <= MOBILE_LAYOUT_MAX_PX;
}

/** Time for the viewport to return to its size after a fullscreen exit */
const FULLSCREEN_EXIT_SETTLE_MS = 400;

let viewportListenerBound = false;
let mobileLayoutMql = null;
let onMobileLayoutChange = null;
let onFullscreenChange = null;
let settleTimer = null;

function isLayoutHeld() {
  const fullscreenElement = document.fullscreenElement ?? document.webkitFullscreenElement;
  return Boolean(fullscreenElement) && window.matchMedia("(pointer: coarse)").matches;
}

export function initViewportLayoutListener() {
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
export function resetViewportLayoutForTests() {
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
