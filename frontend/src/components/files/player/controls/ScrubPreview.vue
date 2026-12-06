<template>
  <Teleport :to="fullscreenHost" :disabled="!fullscreenHost">
    <div ref="popup" class="fb-scrub-preview" aria-hidden="true">
      <div ref="frame" class="fb-scrub-preview__frame">
        <img ref="img" alt="" decoding="async" />
        <div ref="loadingEl" class="fb-scrub-preview__loading" hidden>
          <LoadingSpinner size="small" />
        </div>
        <span ref="timeEl" class="fb-scrub-preview__time" aria-hidden="true"></span>
      </div>
      <div ref="arrowEl" class="fb-scrub-preview__arrow" aria-hidden="true"></div>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import { onBeforeUnmount, useTemplateRef } from "vue";
import LoadingSpinner from "@/components/ui/feedback/LoadingSpinner.vue";
import { useFullscreen } from "@/composables/preview/useFullscreen.ts";
import { errorName, type PlayerError } from "@/player/playerErrors.ts";
import { getters } from "@/store/index.ts";
import { formatDuration } from "@/utils/files/files.js";
import { fetchPreviewImage } from "@/utils/preview/previewRequests.ts";

const props = defineProps<{
  getMedia: () => HTMLMediaElement | null | undefined;
  getSlider: () => HTMLElement | null | undefined;
  getContainer: () => HTMLElement | null | undefined;
  buildPreviewUrl: (atPercentage: number) => string;
  getDuration?: () => number;
}>();

const SCRUB_PREVIEW_VISIBLE_CLASS = "fb-scrub-preview--visible";
const DEFAULT_MIN_INTERVAL_MS = 500;
const DEFAULT_PREVIEW_WIDTH_PX = 600;
const DEFAULT_MAX_PREVIEW_HEIGHT_PX = 600;
const MOBILE_LANDSCAPE_PREVIEW_WIDTH_PX = 280;
const MOBILE_LANDSCAPE_MAX_PREVIEW_HEIGHT_PX = 160;
const MOBILE_LANDSCAPE_QUERY = "(pointer: coarse) and (orientation: landscape)";
const DEFAULT_PLACEHOLDER_ASPECT = 16 / 9;
const DEFAULT_SCRUB_PERCENT_STEP = 1;
const MAX_SCRUB_FETCH_PERCENT = 99; // 99 to never request a preview at the exact end of the media, it was causing an error.
const MIN_SCRUB_FETCH_PERCENT = 1; // same as above, but difference is that there it wasn't an error, it was showing a wrong thumbnail instead.
const MAX_CACHE_ENTRIES = 24;
const VIEWPORT_MARGIN_PX = 16;
const GAP_ABOVE_PROGRESS_PX = 14;
const ARROW_EDGE_MARGIN_PX = 14;

const fullscreenHost = useFullscreen();

const popupRef = useTemplateRef<HTMLDivElement>("popup");
const frameRef = useTemplateRef<HTMLDivElement>("frame");
const imgRef = useTemplateRef<HTMLImageElement>("img");
const loadingRef = useTemplateRef<HTMLDivElement>("loadingEl");
const timeRef = useTemplateRef<HTMLSpanElement>("timeEl");
const arrowRef = useTemplateRef<HTMLDivElement>("arrowEl");

interface ScrubPreviewViewport {
  progressTop?: number;
  viewportWidth?: number;
  viewportHeight?: number;
}

interface ScrubPreviewSize {
  width: number;
  height: number;
}

interface ScrubPreviewHorizontalBounds {
  left: number;
  right: number;
}

function formatTime(seconds: number): string {
  return formatDuration(seconds) || "0:00";
}

function quantizeScrubPercent(percent: number, step = DEFAULT_SCRUB_PERCENT_STEP): number {
  if (!Number.isFinite(percent)) {
    return 0;
  }
  const clamped = Math.max(0, Math.min(100, percent));
  if (!(step > 0)) {
    return Math.round(clamped);
  }
  const bucket = Math.round(clamped / step) * step;
  return Math.max(0, Math.min(100, bucket));
}

function scrubPreviewDelayMs(lastFetchAt: number, now: number, minIntervalMs = DEFAULT_MIN_INTERVAL_MS): number {
  const elapsed = now - lastFetchAt;
  return elapsed >= minIntervalMs ? 0 : minIntervalMs - elapsed;
}

function isMouseEvent(event: Event): event is MouseEvent {
  return "clientX" in event;
}

function isTouchEvent(event: Event): event is TouchEvent {
  return "touches" in event || "changedTouches" in event;
}

function scrubClientXFromEvent(event?: Event | null): number | null {
  if (!event) {
    return null;
  }
  if (isMouseEvent(event) && Number.isFinite(event.clientX)) {
    return event.clientX;
  }
  const touch = isTouchEvent(event) ? (event.changedTouches?.[0] ?? event.touches?.[0]) : undefined;
  return touch && Number.isFinite(touch.clientX) ? touch.clientX : null;
}

function scrubRawPercentFromEvent(slider: HTMLElement, event: Event): number {
  const clientX = scrubClientXFromEvent(event);
  if (clientX === null) {
    return 0;
  }
  const rect = slider.getBoundingClientRect();
  if (!(rect.width > 0)) {
    return 0;
  }
  return Math.max(0, Math.min(100, ((clientX - rect.left) / rect.width) * 100));
}

function fitScrubPreviewImageSize(
  imageWidth: number,
  imageHeight: number,
  viewport: ScrubPreviewViewport = {},
  maxWidthPx = DEFAULT_PREVIEW_WIDTH_PX,
  maxHeightPx = DEFAULT_MAX_PREVIEW_HEIGHT_PX,
): ScrubPreviewSize | null {
  if (!Number.isFinite(imageWidth) || !Number.isFinite(imageHeight) || imageWidth <= 0 || imageHeight <= 0) {
    return null;
  }

  const viewportWidth = viewport.viewportWidth ?? window.innerWidth;
  const viewportHeight = viewport.viewportHeight ?? window.innerHeight;
  const progressTop = viewport.progressTop ?? viewportHeight;

  const viewportMaxWidth = Math.max(1, viewportWidth - VIEWPORT_MARGIN_PX * 2);
  const viewportMaxHeight = Math.max(
    1,
    progressTop - VIEWPORT_MARGIN_PX - GAP_ABOVE_PROGRESS_PX,
  );
  const maxWidth = Math.max(1, Math.min(maxWidthPx, viewportMaxWidth));
  const maxHeight = Math.max(1, Math.min(maxHeightPx, viewportMaxHeight));

  const scale = Math.min(1, maxWidth / imageWidth, maxHeight / imageHeight);

  return {
    width: Math.max(1, Math.round(imageWidth * scale)),
    height: Math.max(1, Math.round(imageHeight * scale)),
  };
}

let cachedRemPx: number | null = null;
let isResizeBound = false;

function invalidateRemPx(): void {
  cachedRemPx = null;
}

/** bounds for the popup accounting for the sidebar width if open */
function getScrubPreviewHorizontalBounds(
  container: HTMLElement | null | undefined,
  isFullscreen: boolean,
): ScrubPreviewHorizontalBounds {
  let left = 0;
  let right = window.innerWidth;

  if (container instanceof HTMLElement) {
    const rect = container.getBoundingClientRect();
    if (rect.width > 0) {
      left = rect.left;
      right = rect.right;
    }
  }
  if (getters.isSidebarVisible() && !isFullscreen) {
    if (!cachedRemPx) {
      cachedRemPx = Number.parseFloat(getComputedStyle(document.documentElement).fontSize) || 16;
      if (!isResizeBound) {
        window.addEventListener("resize", invalidateRemPx, { passive: true });
        isResizeBound = true;
      }
    }
    left = Math.max(left, getters.sidebarWidth() * cachedRemPx);
  }
  if (right <= left) {
    // fallback to viewport when no sidebar
    return { left: 0, right: window.innerWidth };
  }
  return { left, right };
}

function positionScrubPreviewArrow(arrowEl: HTMLElement, popup: HTMLElement, clientX: number): void {
  const popupRect = popup.getBoundingClientRect();
  const width = popupRect.width || 1;
  const margin = ARROW_EDGE_MARGIN_PX;
  const offset = Math.max(margin, Math.min(width - margin, clientX - popupRect.left));
  arrowEl.style.left = `${offset}px`;
}

function positionScrubPreviewPopup(
  popup: HTMLElement,
  progressRect: DOMRect,
  clientX: number,
  bounds: ScrubPreviewHorizontalBounds = { left: 0, right: window.innerWidth },
): void {
  const width = popup.offsetWidth || DEFAULT_PREVIEW_WIDTH_PX;
  const half = width / 2;
  const margin = 8;
  const minX = bounds.left + half + margin;
  const maxX = bounds.right - half - margin;
  const clampedX = maxX >= minX
    ? Math.max(minX, Math.min(maxX, clientX))
    : (bounds.left + bounds.right) / 2;

  popup.style.left = `${clampedX}px`;
  popup.style.top = `${progressRect.top}px`;
}

function bind(media: HTMLMediaElement, slider: HTMLElement): (() => void) | null {
  const popup = popupRef.value;
  const frame = frameRef.value;
  const img = imgRef.value;
  const loadingEl = loadingRef.value;
  const timeEl = timeRef.value;
  const arrowEl = arrowRef.value;
  if (!popup || !frame || !img || !loadingEl || !timeEl || !arrowEl) {
    return null;
  }
  const container = props.getContainer();
  const isFullscreen = () => fullscreenHost.value !== null;
  const isMobileLandscape = () => window.matchMedia(MOBILE_LANDSCAPE_QUERY).matches;
  const minIntervalMs = DEFAULT_MIN_INTERVAL_MS;
  const scrubPercentStep = DEFAULT_SCRUB_PERCENT_STEP;

  const onFullscreenChange = () => {
    if (lastPositionEvent) {
      positionPopup(lastPositionEvent);
    }
  };

  document.addEventListener("fullscreenchange", onFullscreenChange);
  document.addEventListener("webkitfullscreenchange", onFullscreenChange);

  const cache = new Map<number, string>();
  let lastFailedPercent: number | null = null;
  let scrubbing = false;
  let hovering = false;
  let pendingPercent: number | null = null;
  /** Percent bucket currently shown in the popup */
  let displayedPercent: number | null = null;
  /** Uncached bucket we're loading toward (spinner shown once per bucket). */
  let pendingVisualPercent: number | null = null;
  let lastFetchedPercent: number | null = null;
  let inFlightPercent: number | null = null;
  let lastFetchAt = 0;
  let debounceTimer: ReturnType<typeof setTimeout> | undefined;
  let fetchScheduled = false;
  let abortController: AbortController | null = null;
  let lastPositionEvent: Event | null = null;

  const previewActive = () => scrubbing || hovering;

  const hasFrameImage = () => {
    const src = img.currentSrc || img.src;
    return typeof src === "string" && src.length > 0;
  };

  const getViewport = () => {
    const progressRect = slider.getBoundingClientRect();
    const bounds = getScrubPreviewHorizontalBounds(container, isFullscreen());
    return {
      progressTop: progressRect.top,
      viewportWidth: bounds.right - bounds.left,
      viewportHeight: window.innerHeight,
    };
  };

  const applyFrameSize = (width: number, height: number) => {
    frame.style.width = `${width}px`;
    frame.style.height = `${height}px`;
  };

  const clearFrameSize = () => {
    frame.style.width = "";
    frame.style.height = "";
  };

  let lastKnownAspect: number | null = null;
  const getPlaceholderAspect = () => {
    if (media instanceof HTMLVideoElement) {
      const w = media.videoWidth;
      const h = media.videoHeight;
      if (Number.isFinite(w) && Number.isFinite(h) && w > 0 && h > 0) {
        return w / h;
      }
    }
    return lastKnownAspect ?? DEFAULT_PLACEHOLDER_ASPECT;
  };

  /** Fit the frame from aspect ratio */
  const applyFrameSizeForAspect = (aspect: number) => {
    const previewWidthPx = isMobileLandscape() ? MOBILE_LANDSCAPE_PREVIEW_WIDTH_PX : DEFAULT_PREVIEW_WIDTH_PX;
    const previewMaxHeightPx = isMobileLandscape()
      ? MOBILE_LANDSCAPE_MAX_PREVIEW_HEIGHT_PX
      : DEFAULT_MAX_PREVIEW_HEIGHT_PX;
    const fitted = fitScrubPreviewImageSize(
      previewWidthPx,
      Math.round(previewWidthPx / aspect),
      getViewport(),
      previewWidthPx,
      previewMaxHeightPx,
    );
    if (fitted) {
      applyFrameSize(fitted.width, fitted.height);
    }
  };
  const applyPlaceholderFrameSize = () => {
    applyFrameSizeForAspect(getPlaceholderAspect());
  };

  const setLoading = (loading: boolean) => {
    loadingEl.hidden = !loading;
    frame.classList.toggle("fb-scrub-preview__frame--loading", loading);
    frame.classList.toggle("fb-scrub-preview__frame--empty", loading && !hasFrameImage());
  };

  const showLoadingPlaceholder = () => {
    applyPlaceholderFrameSize();
    setLoading(true);
  };

  /** Spinner over existing frame, or placeholder when nothing loaded yet */
  const setPendingLoading = () => {
    if (hasFrameImage()) {
      setLoading(true);
      return;
    }
    showLoadingPlaceholder();
  };

  const markDisplayed = (percentInt: number) => {
    displayedPercent = percentInt;
    pendingVisualPercent = null;
    setLoading(false);
  };

  const updateFrameFromImage = () => {
    if (img.naturalWidth <= 0 || img.naturalHeight <= 0) {
      return;
    }
    lastKnownAspect = img.naturalWidth / img.naturalHeight;
    applyFrameSizeForAspect(lastKnownAspect);
    if (lastPositionEvent) {
      positionPopup(lastPositionEvent);
    }
  };

  const syncFrameToLoadedImage = () => {
    if (!img.complete || img.naturalWidth <= 0 || img.naturalHeight <= 0) {
      return false;
    }
    updateFrameFromImage();
    return true;
  };

  const onImageLoad = () => {
    if (pendingPercent !== null) {
      const expectedSrc = cache.get(pendingPercent);
      if (!expectedSrc || img.src !== expectedSrc) {
        return;
      }
      if (syncFrameToLoadedImage()) {
        markDisplayed(pendingPercent);
      }
      return;
    }
    if (syncFrameToLoadedImage()) {
      setLoading(false);
    }
  };
  const onImageError = () => {
    setLoading(false);
  };

  img.addEventListener("load", onImageLoad);
  img.addEventListener("error", onImageError);

  const hide = () => {
    popup.classList.remove(SCRUB_PREVIEW_VISIBLE_CLASS);
    img.removeAttribute("src");
    clearFrameSize();
    setLoading(false);
    displayedPercent = null;
    pendingVisualPercent = null;
  };

  const show = () => {
    popup.classList.add(SCRUB_PREVIEW_VISIBLE_CLASS);
  };

  const positionPopup = (event: Event) => {
    const clientX = scrubClientXFromEvent(event);
    if (clientX === null) {
      return;
    }
    const progressRect = slider.getBoundingClientRect();
    const bounds = getScrubPreviewHorizontalBounds(container, isFullscreen());
    positionScrubPreviewPopup(popup, progressRect, clientX, bounds);
    // clamp to the progress bar edges
    const arrowClientX = Math.max(progressRect.left, Math.min(progressRect.right, clientX));
    positionScrubPreviewArrow(arrowEl, popup, arrowClientX);
  };

  const updateTimeLabel = (percent: number) => {
    const duration = props.getDuration ? props.getDuration() : media.duration;
    if (!Number.isFinite(duration) || duration <= 0) {
      timeEl.textContent = formatTime(0);
      return;
    }
    timeEl.textContent = formatTime((duration / 100) * percent);
  };

  const trimCache = () => {
    while (cache.size > MAX_CACHE_ENTRIES) {
      const oldest = cache.keys().next().value;
      if (oldest === undefined) {
        return;
      }
      const url = cache.get(oldest);
      if (url) {
        URL.revokeObjectURL(url);
      }
      cache.delete(oldest);
    }
  };

  const applyCachedImage = (percentInt: number) => {
    const cached = cache.get(percentInt);
    if (!cached) {
      return false;
    }
    if (img.src === cached && syncFrameToLoadedImage()) {
      markDisplayed(percentInt);
      return true;
    }
    img.src = cached;
    if (syncFrameToLoadedImage()) {
      markDisplayed(percentInt);
      return true;
    }
    setLoading(true);
    return true;
  };

  const clearFetchSchedule = () => {
    clearTimeout(debounceTimer);
    debounceTimer = undefined;
    fetchScheduled = false;
  };

  const scheduleFetch = () => {
    if (!previewActive() || pendingPercent === null) {
      return;
    }

    const target = pendingPercent;
    if (cache.has(target)) {
      lastFetchedPercent = target;
      applyCachedImage(target);
      return;
    }
    if (target === lastFailedPercent) {
      // Don't retry, but keep the spinner for feedback.
      setLoading(true);
      return;
    }
    if (inFlightPercent !== null || fetchScheduled) {
      return;
    }

    fetchScheduled = true;
    const delay = scrubPreviewDelayMs(lastFetchAt, Date.now(), minIntervalMs);
    debounceTimer = setTimeout(() => {
      debounceTimer = undefined;

      const nextTarget = pendingPercent;
      if (nextTarget === null || !previewActive()) {
        fetchScheduled = false;
        return;
      }
      if (cache.has(nextTarget)) {
        fetchScheduled = false;
        lastFetchedPercent = nextTarget;
        applyCachedImage(nextTarget);
        return;
      }
      if (nextTarget === lastFailedPercent) {
        fetchScheduled = false;
        setLoading(true);
        return;
      }

      // Reserve the slot and stamp the interval before any async work
      // so rapid scrub events cannot start a second request within minIntervalMs.
      lastFetchAt = Date.now();
      inFlightPercent = nextTarget;
      fetchScheduled = false;

      void fetchPreview(nextTarget).finally(() => {
        if (inFlightPercent === nextTarget) {
          inFlightPercent = null;
        }
        if (!previewActive() || pendingPercent === null) {
          return;
        }
        if (pendingPercent === lastFailedPercent) {
          setLoading(true);
          return;
        }
        if (
          pendingPercent !== lastFetchedPercent
          && !cache.has(pendingPercent)
          && inFlightPercent !== pendingPercent
        ) {
          scheduleFetch();
        }
      });
    }, delay);
  };

  const fetchPreview = async (percentInt: number): Promise<void> => {
    if (cache.has(percentInt)) {
      lastFetchedPercent = percentInt;
      applyCachedImage(percentInt);
      if (inFlightPercent === percentInt) {
        inFlightPercent = null;
      }
      return;
    }

    const url = props.buildPreviewUrl(percentInt);
    abortController?.abort();
    const controller = new AbortController();
    abortController = controller;
    if (inFlightPercent === null) {
      inFlightPercent = percentInt;
    }
    setPendingLoading();

    try {
      const objectUrl = await fetchPreviewImage(url, controller.signal);
      cache.set(percentInt, objectUrl);
      lastFetchedPercent = percentInt;
      if (lastFailedPercent === percentInt) {
        lastFailedPercent = null;
      }
      trimCache();
      if (previewActive() && pendingPercent === percentInt) {
        img.src = objectUrl;
        if (syncFrameToLoadedImage()) {
          markDisplayed(percentInt);
        }
      }
    } catch (err) {
      // Aborts and preview failures are expected while scrubbing quickly.
      if (errorName(err as PlayerError) !== "AbortError") {
        lastFailedPercent = percentInt;
        if (pendingPercent === percentInt) {
          setLoading(true);
        }
      }
    } finally {
      if (inFlightPercent === percentInt) {
        inFlightPercent = null;
      }
      if (abortController === controller) {
        abortController = null;
      }
    }
  };

  const handlePreviewPosition = (event: Event) => {
    const rawPercent = scrubRawPercentFromEvent(slider, event);
    const percentInt = Math.max(
      MIN_SCRUB_FETCH_PERCENT,
      Math.min(quantizeScrubPercent(rawPercent, scrubPercentStep), MAX_SCRUB_FETCH_PERCENT),
    );
    lastPositionEvent = event;
    positionPopup(event);
    show();
    updateTimeLabel(rawPercent);

    if (percentInt === displayedPercent) {
      const displayedSrc = cache.get(displayedPercent);
      if (displayedSrc) {
        pendingPercent = percentInt;
        pendingVisualPercent = null;
        if (img.src !== displayedSrc) {
          applyCachedImage(percentInt);
          return;
        }
        setLoading(false);
        return;
      }
      displayedPercent = null;
    }

    pendingPercent = percentInt;
    if (lastFailedPercent !== null && lastFailedPercent !== percentInt) {
      lastFailedPercent = null;
    }

    if (cache.has(percentInt)) {
      applyCachedImage(percentInt);
      return;
    }

    if (pendingVisualPercent !== percentInt) {
      pendingVisualPercent = percentInt;
      setPendingLoading();
    } else if (hasFrameImage() && (fetchScheduled || inFlightPercent !== null)) {
      setLoading(true);
    }

    if (inFlightPercent !== null || fetchScheduled) {
      return;
    }

    scheduleFetch();
  };

  const cancelHoverPreview = () => {
    hovering = false;
    if (scrubbing) {
      return;
    }
    pendingPercent = null;
    clearFetchSchedule();
    abortController?.abort();
    abortController = null;
    hide();
  };

  const onPointerMove = (event: PointerEvent) => {
    if (scrubbing) {
      handlePreviewPosition(event);
      return;
    }
    if (event.pointerType === "touch") {
      return;
    }
    hovering = true;
    handlePreviewPosition(event);
  };

  const onProgressHoverLeave = () => {
    cancelHoverPreview();
  };

  const onScrubStart = (event: PointerEvent) => {
    if (slider.hasAttribute("data-disabled")) {
      return;
    }
    scrubbing = true;
    handlePreviewPosition(event);
  };

  const onScrubEnd = () => {
    scrubbing = false;
    if (!hovering) {
      pendingPercent = null;
      clearFetchSchedule();
      abortController?.abort();
      abortController = null;
      hide();
    }
  };

  slider.addEventListener("pointerdown", onScrubStart);
  slider.addEventListener("pointermove", onPointerMove);
  slider.addEventListener("pointerup", onScrubEnd);
  slider.addEventListener("pointercancel", onScrubEnd);
  slider.addEventListener("lostpointercapture", onScrubEnd);
  slider.addEventListener("drag-end", onScrubEnd);
  slider.addEventListener("pointerleave", onProgressHoverLeave);

  return () => {
    onScrubEnd();
    cancelHoverPreview();
    slider.removeEventListener("pointerdown", onScrubStart);
    slider.removeEventListener("pointermove", onPointerMove);
    slider.removeEventListener("pointerup", onScrubEnd);
    slider.removeEventListener("pointercancel", onScrubEnd);
    slider.removeEventListener("lostpointercapture", onScrubEnd);
    slider.removeEventListener("drag-end", onScrubEnd);
    slider.removeEventListener("pointerleave", onProgressHoverLeave);
    document.removeEventListener("fullscreenchange", onFullscreenChange);
    document.removeEventListener("webkitfullscreenchange", onFullscreenChange);
    for (const url of cache.values()) {
      URL.revokeObjectURL(url);
    }
    cache.clear();
    lastFailedPercent = null;
    hide();
    img.removeEventListener("load", onImageLoad);
    img.removeEventListener("error", onImageError);
  };
}

let cleanup: (() => void) | null = null;

/** Attaches the popup to the time slider */
function start(): void {
  stop();
  const media = props.getMedia();
  const slider = props.getSlider();
  if (!media || !slider) {
    return;
  }
  cleanup = bind(media, slider);
}

function stop(): void {
  cleanup?.();
  cleanup = null;
}

onBeforeUnmount(stop);
onBeforeUnmount(() => window.removeEventListener("resize", invalidateRemPx));

defineExpose({ start, stop });
</script>

<style scoped>
.fb-scrub-preview {
  position: fixed;
  z-index: 2147483646;
  pointer-events: none;
  transform: translate(-50%, calc(-100% - 14px));
  opacity: 0;
  visibility: hidden;
  transition: opacity 0.12s ease;
}

.fb-scrub-preview--visible {
  opacity: 1;
  visibility: visible;
}

.fb-scrub-preview__frame {
  overflow: hidden;
  position: relative;
  max-height: 600px;
  max-width: 600px;
  border-radius: 14px;
  background: #000;
  border: 2px solid var(--primaryColor);
  box-shadow:
    0 0 0 1px rgb(0 0 0 / 35%),
    0 6px 20px rgb(0 0 0 / 55%),
    0 0 12px color-mix(in srgb, var(--primaryColor) 35%, transparent);
}

.fb-scrub-preview__frame::after {
  content: '';
  position: absolute;
  left: 0;
  right: 0;
  bottom: 0;
  height: 44%;
  background: linear-gradient(to top, rgb(0 0 0 / 60%), rgb(0 0 0 / 0%));
  pointer-events: none;
}

.fb-scrub-preview__frame img {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: contain;
}

.fb-scrub-preview__loading {
  position: absolute;
  inset: 0;
  z-index: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  background: rgb(0 0 0 / 45%);
}

.fb-scrub-preview__loading[hidden] {
  display: none;
}

.fb-scrub-preview__frame--loading:not(.fb-scrub-preview__frame--empty) .fb-scrub-preview__loading {
  background: rgb(0 0 0 / 50%);
}

.fb-scrub-preview__frame--loading:not(.fb-scrub-preview__frame--empty) img {
  opacity: 1;
}

.fb-scrub-preview__loading .loader {
  position: relative;
  z-index: 1;
}

.fb-scrub-preview__time {
  position: absolute;
  left: 50%;
  bottom: 8px;
  transform: translateX(-50%);
  z-index: 1;
  font-size: 13px;
  font-weight: 600;
  line-height: 1;
  color: #fff;
  white-space: nowrap;
  text-shadow:
    0 1px 3px rgb(0 0 0 / 90%),
    0 0 8px rgb(0 0 0 / 60%);
  pointer-events: none;
}

.fb-scrub-preview__arrow {
  position: absolute;
  top: calc(100% - 2px);
  transform: translateX(-50%);
  width: 14px;
  height: 8px;
  pointer-events: none;
}

.fb-scrub-preview__arrow::before {
  content: '';
  position: absolute;
  top: 0;
  left: 0;
  width: 0;
  height: 0;
  border-left: 7px solid transparent;
  border-right: 7px solid transparent;
  border-top: 8px solid var(--primaryColor);
}
</style>
