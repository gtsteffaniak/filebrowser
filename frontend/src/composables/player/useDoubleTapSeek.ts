// Video: only peeks the navigation chrome on edge taps (Video.js gestures own seek and play).
// Audio: double-tap seek until the audio skin takes over (Phase 8).

import { onBeforeUnmount, ref } from "vue";
import type { ShallowRef } from "vue";
import { getters, mutations, state } from "@/store/index.ts";
import { zoneFromClientX } from "@/player/playback/gestureZones.ts";
import { isInLeftNavTapZone, isInRightNavTapZone } from "@/utils/ui/navigationEdgeZones.js";
import type { GestureState } from "./useGestureState.ts";
import type { PlaybackStore } from "./useMediaPlayer.ts";

const SEEK_STEP_SECONDS = 10;

interface DoubleTapSeekOptions {
  player: Readonly<ShallowRef<PlaybackStore | null>>;
  gestures: GestureState;
  getPreviewType: () => "audio" | "video";
  /** Gesture surface of the audio player (the whole player) */
  getAudioGestureRoot: () => HTMLElement | null | undefined;
  /** Gesture surface of the video player (the `<media-container>`) */
  getVideoGestureRoot: () => HTMLElement | null | undefined;
}

/** Double-tap / double-click seek on the left and right edges */
export function useDoubleTapSeek({
  player,
  gestures,
  getPreviewType,
  getAudioGestureRoot,
  getVideoGestureRoot,
}: DoubleTapSeekOptions) {
  const skipFeedbackVisible = ref(false);
  const skipFeedbackSide = ref<"left" | "right">("left");
  const skipFeedbackIcon = ref("replay_10");
  const skipFeedbackKey = ref(0);

  let skipFeedbackTimer: ReturnType<typeof setTimeout> | null = null;
  let doubleTapSeekCleanup: (() => void) | null = null;
  let ignoreClickUntil = 0;

  function setupDoubleTapSeek() {
    if (!player.value) {
      return;
    }
    teardownDoubleTapSeek();
    const surface = getGestureSurface();
    if (!surface || !player.value) return;

    const TAP_MAX_MOVE_PX = 14;
    let touchStart: { id: number; x: number; y: number } | null = null;

    const peekNavChromeForEdgeTap = (clientX: number, zone: string) => {
      if (!state.navigation.enabled) {
        return;
      }
      const moveWithSidebar = getters.isSidebarVisible() && getters.isStickySidebar();
      const sidebarWidthEm = state.sidebar?.width || 20;
      const opts = { moveWithSidebar, sidebarWidthEm };
      if (zone === 'left' && isInLeftNavTapZone(clientX, opts)) {
        mutations.peekNavigationChrome('left');
      } else if (zone === 'right' && isInRightNavTapZone(clientX)) {
        mutations.peekNavigationChrome('right');
      }
    };

    const zoneFromSurfaceX = (clientX: number) => {
      const rect = surface.getBoundingClientRect();
      return zoneFromClientX(clientX, rect);
    };
    if (getPreviewType() === 'video') {
      // Video.js gestures own seeking and play/pause; only peek the nav chrome on edge taps.
      const onPointerUp = (event: PointerEvent) => {
        if (isControlOrMenuTarget(event.target)) return;
        const zone = zoneFromSurfaceX(event.clientX);
        if (zone === 'left' || zone === 'right') peekNavChromeForEdgeTap(event.clientX, zone);
      };
      surface.addEventListener('pointerup', onPointerUp, { passive: true });
      doubleTapSeekCleanup = () => surface.removeEventListener('pointerup', onPointerUp);
      return;
    }
    const applySeek = (rewind: boolean) => {
      gestures.clearEdgeTapGestureState();
      gestures.clearLongPressTimer();
      gestures.longPressPending.value = false;

      const current = player.value;
      if (!current) return;
      const cur = current.currentTime;
      const dur = current.duration;
      const next = rewind ? cur - SEEK_STEP_SECONDS : cur + SEEK_STEP_SECONDS;
      const max = Number.isFinite(dur) && dur > 0 ? dur : next;
      void current.seek(Math.max(0, Math.min(next, max)));
      flashSkipFeedback(rewind);
    };

    const handleEdgeZoneTap = (zone: string, event?: Event) => {
      const now = Date.now();
      if (zone === gestures.edgeTapLastZone.value && now - gestures.edgeTapLastTime.value < 300) {
        applySeek(zone === 'left');
        if (event) {
          event.preventDefault();
          event.stopPropagation();
        }
        return;
      }
      gestures.edgeTapLastTime.value = now;
      gestures.edgeTapLastZone.value = zone;
      if (event) {
        event.preventDefault();
        event.stopPropagation();
      }
    };

    const handleCenterTap = (event?: Event) => {
      gestures.clearEdgeTapGestureState();
      if (event) {
        event.preventDefault();
        event.stopPropagation();
      }
    };

    const onTouchStart = (event: TouchEvent) => {
      const t = event.touches.length === 1 ? event.touches[0] : null;
      touchStart = t ? { id: t.identifier, x: t.clientX, y: t.clientY } : null;
    };

    const onTouchEnd = (event: TouchEvent) => {
      if (gestures.longPressTriggered.value) {
        return;
      }
      if (gestures.skipNextTap.value) return;

      if (event.changedTouches.length !== 1) return;
      const t = event.changedTouches[0];
      if (!t) return;
      const topEl = typeof document.elementFromPoint === 'function'
        ? document.elementFromPoint(t.clientX, t.clientY)
        : null;
      if (isControlOrMenuTarget(topEl)) {
        gestures.clearEdgeTapGestureState();
        return;
      }
      const moved =
        touchStart !== null &&
        touchStart.id === t.identifier &&
        Math.hypot(t.clientX - touchStart.x, t.clientY - touchStart.y) > TAP_MAX_MOVE_PX;
      touchStart = null;
      const zone = zoneFromSurfaceX(t.clientX);
      if (zone === 'left' || zone === 'right') {
        handleEdgeZoneTap(zone, event);
        peekNavChromeForEdgeTap(t.clientX, zone);
        ignoreClickUntil = Date.now() + 500;
        return;
      }
      if (moved) {
        gestures.clearEdgeTapGestureState();
      } else {
        handleCenterTap(event);
      }
      ignoreClickUntil = Date.now() + 500;
    };
    const onClick = (event: MouseEvent) => {
      if (isControlOrMenuTarget(event.target)) return;
      if (Date.now() < ignoreClickUntil) {
        event.preventDefault();
        event.stopPropagation();
        return;
      }
      if (gestures.skipNextTap.value) return;
      gestures.clearEdgeTapGestureState();
      const zone = zoneFromSurfaceX(event.clientX);
      if (zone === 'left' || zone === 'right') {
        peekNavChromeForEdgeTap(event.clientX, zone);
      }

      event.preventDefault();
      event.stopPropagation();
    };

    const onDblClick = (event: MouseEvent) => {
      if (Date.now() < ignoreClickUntil) {
        return;
      }
      if (isControlOrMenuTarget(event.target)) {
        return;
      }
      const zone = zoneFromSurfaceX(event.clientX);
      if (zone === 'left' || zone === 'right') {
        applySeek(zone === 'left');
        event.preventDefault();
        event.stopPropagation();
      }
    };

    surface.addEventListener('touchstart', onTouchStart, { passive: true });
    surface.addEventListener('touchend', onTouchEnd, { passive: false });
    surface.addEventListener('click', onClick);
    surface.addEventListener('dblclick', onDblClick);

    doubleTapSeekCleanup = () => {
      surface.removeEventListener('touchstart', onTouchStart);
      surface.removeEventListener('touchend', onTouchEnd);
      surface.removeEventListener('click', onClick);
      surface.removeEventListener('dblclick', onDblClick);
      gestures.clearEdgeTapGestureState();
    };
  }

  function teardownDoubleTapSeek() {
    if (typeof doubleTapSeekCleanup === 'function') {
      doubleTapSeekCleanup();
      doubleTapSeekCleanup = null;
    }
  }

  function flashSkipFeedback(rewind: boolean) {
    if (skipFeedbackTimer) {
      clearTimeout(skipFeedbackTimer);
    }
    skipFeedbackSide.value = rewind ? 'left' : 'right';
    skipFeedbackIcon.value = rewind ? 'replay_10' : 'forward_10';
    skipFeedbackKey.value += 1;
    skipFeedbackVisible.value = true;
    skipFeedbackTimer = setTimeout(() => {
      skipFeedbackVisible.value = false;
      skipFeedbackTimer = null;
    }, 700);
  }


  function getGestureSurface() {
    if (
      getPreviewType() === 'audio' &&
      player.value &&
      getAudioGestureRoot()
    ) {
      return getAudioGestureRoot();
    }
    return getVideoGestureRoot() ?? null;
  }

  function isControlOrMenuTarget(target: EventTarget | null | undefined): boolean {
    const el = target as Element | null | undefined;
    if (!el || typeof el.closest !== 'function') return false;
    if (el.closest('.video-controls-center-button')) {
      return true;
    }
    return !!el.closest(
      '[data-interactive], media-controls-content, .media-button, [data-time-slider], media-volume-slider, .media-popup, ' +
      '.audio-side-panel .sliding-tab, ' +
      '.fab-button, ' +
      '.audio-side-panel .lyric-line, ' +
      '.audio-side-panel .repeat-one-btn, ' +
      '.audio-side-panel .queue-item, ' +
      '.audio-side-panel .clear-queue-btn, ' +
      '.lyrics-mobile .lyric-line'
    );
  }

  onBeforeUnmount(() => {
    if (skipFeedbackTimer) {
      clearTimeout(skipFeedbackTimer);
    }
  });

  return {
    skipFeedbackVisible,
    skipFeedbackSide,
    skipFeedbackIcon,
    skipFeedbackKey,
    flashSkipFeedback,
    setupDoubleTapSeek,
    teardownDoubleTapSeek,
    getGestureSurface,
    isControlOrMenuTarget,
  };
}
