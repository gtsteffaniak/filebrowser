import { getters, mutations, state } from "@/store/index.ts";
import { zoneFromClientX } from "@/player/playback/gestureZones.ts";
import { isInLeftNavTapZone, isInRightNavTapZone } from "@/utils/ui/navigationEdgeZones.js";

interface NavChromePeekOptions {
  /** The skin `<media-container>` */
  getSurface: () => HTMLElement | null | undefined;
}

/** True for player controls, menus and app overlays: gestures and edge taps ignore them */
export function isControlOrMenuTarget(target: EventTarget | null | undefined): boolean {
  if (!(target instanceof Element)) return false;
  if (target.closest(".video-controls-center-button")) return true;
  return !!target.closest(
    "[data-interactive], media-controls-content, .media-button, [data-time-slider], media-volume-slider, .media-popup, " +
      ".fab-button, .audio-side-panel button",
  );
}

export function useNavChromePeek({ getSurface }: NavChromePeekOptions) {
  let cleanup: (() => void) | null = null;

  function setupNavChromePeek(): void {
    teardownNavChromePeek();
    const surface = getSurface();
    if (!surface) return;
    const onPointerUp = (event: PointerEvent): void => {
      if (!state.navigation.enabled || isControlOrMenuTarget(event.target)) return;
      const zone = zoneFromClientX(event.clientX, surface.getBoundingClientRect());
      if (zone === "left") {
        const moveWithSidebar = getters.isSidebarVisible() && getters.isStickySidebar();
        const sidebarWidthEm = state.sidebar?.width || 20;
        if (isInLeftNavTapZone(event.clientX, { moveWithSidebar, sidebarWidthEm })) mutations.peekNavigationChrome("left");
      } else if (zone === "right" && isInRightNavTapZone(event.clientX)) {
        mutations.peekNavigationChrome("right");
      }
    };
    surface.addEventListener("pointerup", onPointerUp, { passive: true });
    cleanup = () => surface.removeEventListener("pointerup", onPointerUp);
  }

  function teardownNavChromePeek(): void {
    cleanup?.();
    cleanup = null;
  }

  return { setupNavChromePeek, teardownNavChromePeek };
}
