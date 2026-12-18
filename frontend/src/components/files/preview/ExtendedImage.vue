<template>
  <div class="image-ex-container" ref="container" @touchstart="touchStart" @touchmove.prevent="touchMove" @touchend="touchEnd" @dblclick="zoomAuto"
    @mousedown="mousedownStart" @mousemove="mouseMove" @mouseup="mouseUp" @wheel="wheelMove">
    <!-- Thumbnail placeholder (shown while full image loads, only if cached thumbnail exists) -->
    <img
      v-if="thumbnailSrc && !fullImageLoaded && !isTiff"
      :src="thumbnailSrc"
      class="image-ex-img"
      aria-hidden="true"
    />

    <!-- Loading spinner overlay (shown while full image loads) -->
    <div v-if="!fullImageLoaded" class="image-loading-overlay">
      <LoadingSpinner size="medium" />
    </div>

    <!-- Full image:
         - Always loading in background via JavaScript
         - Hidden until loaded if thumbnail exists, otherwise visible for progressive loading -->
    <img
      v-if="!isTiff"
      class="image-ex-img"
      ref="imgex"
      @load="onLoad"
      @error="onImageError"
      :style="{ display: (thumbnailSrc && !fullImageLoaded) ? 'none' : 'block' }"
      aria-hidden="true"
    />
    <canvas
      v-else
      ref="imgex"
      class="image-ex-img"
      :style="{ display: (thumbnailSrc && !fullImageLoaded) ? 'none' : 'block' }"
    ></canvas>
  </div>
</template>

<script>
import LoadingSpinner from "@/components/ui/feedback/LoadingSpinner.vue";
import { notify } from "@/notify/index.ts";
import { getters, mutations, state } from "@/store/index.ts";
import { acquireBestCachedThumbnailBlob, getBestCachedImage, releaseThumbnailBlob } from "@/utils/cache/imageCache.ts";
import { isRawImageMimeType } from "@/utils/files/mimetype.js";
import { resourcesApi } from "@/api/index.js";
import { refreshViewToken, requestViewIdentity } from "@/api/viewToken.js";
import { throttle } from "@/utils/browser/timing.ts";

export default {
  components: {
    LoadingSpinner,
  },
  props: {
    src: {
      type: String,
      default: null,
    },
  },
  emits: {
    "navigate-previous": () => true,
    "navigate-next": () => true,
    "close-preview": () => true,
  },
  data() {
    return {
      thumbBlobKey: null, // only read in lifecycle/sync code, never during render
      moveDisabledTime: 200,
      classList: [],
      zoomStep: 0.25,
      scale: 1,
      lastX: null,
      lastY: null,
      inDrag: false,
      touches: 0,
      lastTouchDistance: 0,
      moveDisabled: false,
      disabledTimer: null,
      imageLoaded: false,
      fullImageLoaded: false,
      loadTimeout: null,
      position: {
        center: { x: 0, y: 0 },
        relative: { x: 0, y: 0 },
      },
      maxScale: 4,
      minScale: 1,
      isTiff: false,
      // Full-frame edge gestures (touch + mouse), zoom scale === 1 only
      edgeKind: null, // null | 'horizontal' | 'vertical-dismiss'
      edgeGestureActive: false, // true only when this touch started at scale 1
      edgeStartX: 0,
      edgeStartY: 0,
      edgeStartClientX: 0,
      edgeDx: 0,
      edgeDy: 0,
      dragOffsetX: 0,
      dragOffsetY: 0,
      gestureDecided: false,
      gestureSnapBack: false,
      edgeMouseActive: false,
      showNavHint: false,
      navHintDir: 'next', // 'prev' | 'next' — chevrons match nextPrevious.vue
      showDismissHint: false,
      dismissFlashActive: false,
      edgeHintPx: 44,
      edgeCommitX: 130,
      edgeCommitY: 110,
      edgeRubberMax: 100,
      pinchActive: false,
      viewTokenRetried: false,
      thumbBlobUrl: null, // blob of the cached thumbnail
      zoomTapStartX: 0,
      zoomTapStartY: 0,
      zoomTapMoved: false,
      zoomTapToggleTimer: null,
      zoomMouseMoved: false,
      zoomMouseStartX: 0,
      zoomMouseStartY: 0,
    };
  },
  computed: {
    source() {
      return state.req?.source;
    },
    path() {
      return state.req?.path;
    },
    isLoaded() {
      return !("preview-img" in (state?.loading || {}));
    },
    isHeicOrHeif() {
      const type = state.req?.type;
      return type === "image/heic" || type === "image/heif";
    },
    /** Full-resolution source for the viewer (Safari HEIC/HEIF uses the native file, not size=original). */
    fullImageSrc() {
      if (!this.isHeicOrHeif || !state.isSafari || !state.req) {
        return this.src;
      }
      const viewToken = state.req.viewToken;
      const typeHint = state.req.type || state.req.name;
      if (getters.isShare()) {
        return resourcesApi.getViewURL(
          state.req.source,
          state.req.path,
          viewToken,
          {
            path: state.shareInfo.subPath,
            hash: state.shareInfo.hash,
          },
          false,
          typeHint,
        );
      }
      return resourcesApi.getViewURL(
        state.req.source,
        state.req.path,
        viewToken,
        null,
        false,
        typeHint,
      );
    },
    // Cached preview thumbs (from listing's preview API) shown while the full image loads.
    thumbnailLookup() {
      if (!state?.req) {
        return null;
      }
      if (!this.path || !state.req.hasPreview) {
        return null;
      }
      const skipHeicThumbnail = this.isHeicOrHeif && !state.isSafari && state.req.hasPreview;
      const skipRawThumbnail = isRawImageMimeType(state.req?.type);
      if (skipHeicThumbnail || skipRawThumbnail) {
        return null;
      }
      // For shares, use shareInfo.hash as the source; otherwise use this.source
      const source = getters.isShare() ? state.shareInfo?.hash : this.source;
      return { source, path: this.path, modified: state.req?.modified };
    },
    cachedThumbnailUrl() {
      const lookup = this.thumbnailLookup;
      return lookup ? getBestCachedImage(lookup.source, lookup.path, lookup.modified) : null;
    },
    // Prefer the blob over the URL
    thumbnailSrc() {
      return this.thumbBlobUrl || this.cachedThumbnailUrl;
    },
    navigationGestureAllowed() {
      return state.navigation.enabled && getters.currentPrompt() === null;
    },
    hasImagePrevious() {
      return this.navigationGestureAllowed && state.navigation.previousLink !== '';
    },
    hasImageNext() {
      return this.navigationGestureAllowed && state.navigation.nextLink !== '';
    },
    navPrevCommitReady() {
      const ax = Math.abs(this.edgeDx);
      const ay = Math.abs(this.edgeDy);
      return (
        this.hasImagePrevious &&
        this.edgeDx >= this.edgeCommitX &&
        ax >= ay
      );
    },
    navNextCommitReady() {
      const ax = Math.abs(this.edgeDx);
      const ay = Math.abs(this.edgeDy);
      return (
        this.hasImageNext &&
        this.edgeDx <= -this.edgeCommitX &&
        ax >= ay
      );
    },
    dismissCommitReady() {
      const ax = Math.abs(this.edgeDx);
      const ay = Math.abs(this.edgeDy);
      return this.edgeDy >= this.edgeCommitY && ay >= ax;
    },
  },
  created() {
    this.syncThumbnailBlob();
  },
  async mounted() {
    this.isTiff = this.checkIfTiff(this.src);

    // Step 1: Cache check happens automatically via thumbnailUrl computed property

    // Step 2: Always start loading the real image
    if (this.isTiff) {
      this.decodeTiff(this.src);
    }

    const container = this.$refs.container;
    for (const className of this.classList) {
      container.classList.add(className);
    }
    if (getComputedStyle(container).width === "0px") {
      container.style.width = "100%";
    }
    if (getComputedStyle(container).height === "0px") {
      container.style.height = "100%";
    }

    window.addEventListener("resize", this.onResize);

    if (!this.isTiff) {
      // Use nextTick to ensure element exists
      await this.$nextTick();
      this.loadFullImage();
    }
  },
  beforeUnmount() {
    this.dropThumbnailBlob();
    mutations.setLoading("preview-img", false);
    // Clear any pending timeout
    if (this.loadTimeout) {
      clearTimeout(this.loadTimeout);
      this.loadTimeout = null;
    }
    if (this.disabledTimer) {
      clearTimeout(this.disabledTimer);
      this.disabledTimer = null;
    }
    this.cancelZoomTapNavToggle();
    this.teardownEdgeMouseListeners();
    mutations.setNavigationGestureHint({});
    window.removeEventListener("resize", this.onResize);
    document.removeEventListener("mouseup", this.onMouseUp);
  },
  methods: {
    dropThumbnailBlob() {
      if (this.thumbBlobKey) {
        releaseThumbnailBlob(this.thumbBlobKey);
        this.thumbBlobKey = null;
      }
      this.thumbBlobUrl = null;
    },
    /** Takes the cached thumbnail blob for the current image, if one is still held. */
    syncThumbnailBlob() {
      this.dropThumbnailBlob();
      const lookup = this.thumbnailLookup;
      if (!lookup) {
        return;
      }
      const hit = acquireBestCachedThumbnailBlob(lookup.source, lookup.path, lookup.modified);
      if (hit) {
        this.thumbBlobKey = hit.key;
        this.thumbBlobUrl = hit.blobUrl;
      }
    },
    syncNavigationGestureHintToStore() {
      let kind = null;
      let commitReady = false;
      let flashClose = false;
      if (this.dismissFlashActive) {
        kind = 'close';
        commitReady = this.dismissCommitReady;
        flashClose = true;
      } else if (this.showDismissHint) {
        kind = 'close';
        commitReady = this.dismissCommitReady;
      } else if (this.showNavHint && this.navHintDir === 'prev' && this.hasImagePrevious) {
        kind = 'previous';
        commitReady = this.navPrevCommitReady;
      } else if (this.showNavHint && this.navHintDir === 'next' && this.hasImageNext) {
        kind = 'next';
        commitReady = this.navNextCommitReady;
      }
      mutations.setNavigationGestureHint({ kind, commitReady, flashClose });
    },
    cancelZoomTapNavToggle() {
      if (this.zoomTapToggleTimer) {
        clearTimeout(this.zoomTapToggleTimer);
        this.zoomTapToggleTimer = null;
      }
    },
    scheduleZoomTapNavToggle() {
      this.cancelZoomTapNavToggle();
      this.zoomTapToggleTimer = setTimeout(() => {
        this.zoomTapToggleTimer = null;
        if (this.navigationGestureAllowed) {
          mutations.toggleNavigationChrome();
        }
      }, 300);
    },
    tryToggleNavOnZoomedTap(startX, startY, endX, endY) {
      const ax = Math.abs(endX - startX);
      const ay = Math.abs(endY - startY);
      if (ax < this.edgeHintPx && ay < this.edgeHintPx) {
        this.scheduleZoomTapNavToggle();
      }
    },
    async loadFullImage() {
      const fullSrc = this.fullImageSrc;
      if (!fullSrc) return;
      mutations.setLoading("preview-img", true);

      // Set src directly via JavaScript to avoid Vue's HTML entity encoding in template bindings
      // Vue HTML-encodes & to &amp; when using :src="src" in templates
      await this.$nextTick();
      if (this.$refs.imgex && 'src' in this.$refs.imgex) {
        // Decode any HTML entities (Vue shouldn't encode props, but decode just in case)
        const cleanSrc = String(fullSrc).replace(/&amp;/g, '&');
        this.$refs.imgex.src = cleanSrc;
      }
    },
    onLoad() {
      // Step 3: Real image loaded - hide thumbnail and show image
      this.imageLoaded = true;
      this.fullImageLoaded = true;
      this.dropThumbnailBlob();
      // Clear the timeout if image loaded successfully
      if (this.loadTimeout) {
        clearTimeout(this.loadTimeout);
        this.loadTimeout = null;
      }
      mutations.setLoading("preview-img", false);
      // fullImageLoaded flips display from none → block via :style. Vue hasn't
      // updated the DOM yet, so setCenter() in the same tick sees clientWidth/Height 0.
      // Defer until after layout so centering / transform apply correctly.
      this.scheduleSetCenter();
    },
    onImageError(event) {
      const img = event.target;
      const actualSrc = img?.src || '';

      // If the error is due to &amp; in URL, try to fix it
      if (actualSrc?.includes('&amp;')) {
        const fixedSrc = actualSrc.replace(/&amp;/g, '&');
        if (img) {
          img.src = fixedSrc;
          return; // Let it retry with fixed URL
        }
      }

      if (!this.viewTokenRetried && state.req?.source) {
        this.viewTokenRetried = true;
        const viewIdentity = requestViewIdentity(state.req);
        void refreshViewToken(state.req.source, state.req.viewToken)
          .then((data) => {
            if (requestViewIdentity(state.req) === viewIdentity) {
              mutations.setRequestViewToken(data.viewToken);
            }
          })
          .catch(() => {
            this.finishImageError(img);
          });
        return;
      }

      this.finishImageError(img);
    },
    finishImageError(img) {
      this.imageLoaded = true;
      this.fullImageLoaded = true;
      mutations.setLoading("preview-img", false);
      if (img) {
        img.style.display = 'block';
      }
      this.scheduleSetCenter();
    },
    checkIfTiff(src) {
      const sufs = ["tif", "tiff", "dng", "cr2", "nef"];
      const suff = src.split(".").pop().toLowerCase();
      return sufs.includes(suff);
    },
    async decodeTiff(src) {
      try {
        const response = await fetch(src);
        if (!response.ok) {
          throw new Error("Network response was not ok");
        }
        const blob = await response.blob();
        const imgex = this.$refs.imgex;
        if (imgex) {
          imgex.src = URL.createObjectURL(blob);
          imgex.onload = () => URL.revokeObjectURL(imgex.src);
        }
      } catch (_e) {
        notify.showError("Error decoding TIFF");
      }
    },
    onMouseUp() {
      this.inDrag = false;
    },
    async scheduleSetCenter() {
      await this.$nextTick();
      requestAnimationFrame(() => {
        this.setCenter();
        const img = this.$refs.imgex;
        const container = this.$refs.container;
        if (
          img &&
          this.fullImageLoaded &&
          (!img.clientWidth || !img.clientHeight)
        ) {
          requestAnimationFrame(() => this.setCenter());
        }
        // Force layout + compositor to pick up the decoded bitmap. Without this,
        // WebKit/Blink sometimes leave the promoted layer black until display/position
        // is toggled in DevTools or the window is resized.
        requestAnimationFrame(() => {
          if (!img || !this.fullImageLoaded) {
            return;
          }
          void container?.offsetHeight;
          void img.offsetHeight;
          const prevOp = img.style.opacity;
          img.style.opacity = '0.9999';
          requestAnimationFrame(() => {
            img.style.opacity = prevOp;
          });
        });
      });
    },
    onResize: throttle(function () {
      if (this.imageLoaded) {
        this.setCenter();
      }
    }, 100),
    rubberband(value, max) {
      const sign = value < 0 ? -1 : 1;
      const a = Math.abs(value);
      if (a <= max) {
        return value;
      }
      return sign * (max + (a - max) * 0.32);
    },
    applyImgTransform() {
      const img = this.$refs.imgex;
      if (!img) {
        return;
      }
      const transition = this.gestureSnapBack
        ? 'transform 0.22s cubic-bezier(0.32, 0.72, 0, 1)'
        : 'none';
      img.style.transition = transition;
      if (this.scale === 1) {
        img.style.transform = `translate3d(calc(-50% + ${this.dragOffsetX}px), calc(-50% + ${this.dragOffsetY}px), 0) scale(1)`;
      } else {
        const { x: rx, y: ry } = this.position.relative;
        img.style.transform = `translate3d(calc(-50% + ${rx}px), calc(-50% + ${ry}px), 0) scale(${this.scale})`;
      }
    },
    decideEdgeKind() {
      if (this.edgeKind) {
        return;
      }
      const ax = Math.abs(this.edgeDx);
      const ay = Math.abs(this.edgeDy);
      if (ax < 12 && ay < 12) {
        return;
      }
      if (this.edgeDy > ax * 1.12 && this.edgeDy > 14) {
        this.edgeKind = 'vertical-dismiss';
        this.gestureDecided = true;
      } else if (ax > ay * 1.12 && ax > 14) {
        this.edgeKind = 'horizontal';
        this.gestureDecided = true;
      }
    },
    applyEdgeVisuals() {
      if (!this.edgeKind) {
        const ax = Math.abs(this.edgeDx);
        const ay = Math.abs(this.edgeDy);
        if (ax <= 8 && ay <= 8) {
          this.dragOffsetX = 0;
          this.dragOffsetY = 0;
          this.showNavHint = false;
          this.showDismissHint = false;
          this.applyImgTransform();
          this.syncNavigationGestureHintToStore();
          return;
        }
        if (ax > ay) {
          this.dragOffsetX = this.rubberband(this.edgeDx, this.edgeRubberMax);
          this.dragOffsetY = 0;
          this.showNavHint = ax >= this.edgeHintPx;
          this.navHintDir = this.edgeDx > 0 ? 'prev' : 'next';
          if (this.navHintDir === 'prev' && !this.hasImagePrevious) {
            this.showNavHint = false;
          }
          if (this.navHintDir === 'next' && !this.hasImageNext) {
            this.showNavHint = false;
          }
          this.showDismissHint = false;
        } else {
          this.dragOffsetX = 0;
          const downward = Math.max(this.edgeDy, 0);
          this.dragOffsetY = this.rubberband(downward, this.edgeRubberMax);
          this.showDismissHint = this.edgeDy >= this.edgeHintPx;
          this.showNavHint = false;
        }
        this.applyImgTransform();
        this.syncNavigationGestureHintToStore();
        return;
      }
      if (this.edgeKind === 'horizontal') {
        this.dragOffsetX = this.rubberband(this.edgeDx, this.edgeRubberMax);
        this.dragOffsetY = 0;
        const adx = Math.abs(this.edgeDx);
        this.showNavHint = adx >= this.edgeHintPx;
        this.navHintDir = this.edgeDx > 0 ? 'prev' : 'next';
        if (this.navHintDir === 'prev' && !this.hasImagePrevious) {
          this.showNavHint = false;
        }
        if (this.navHintDir === 'next' && !this.hasImageNext) {
          this.showNavHint = false;
        }
        this.showDismissHint = false;
      } else {
        this.dragOffsetX = 0;
        const downward = Math.max(this.edgeDy, 0);
        this.dragOffsetY = this.rubberband(downward, this.edgeRubberMax);
        this.showDismissHint = this.edgeDy >= this.edgeHintPx;
        this.showNavHint = false;
      }
      this.applyImgTransform();
      this.syncNavigationGestureHintToStore();
    },
    snapBackEdgeGesture() {
      this.gestureSnapBack = true;
      this.dragOffsetX = 0;
      this.dragOffsetY = 0;
      this.showNavHint = false;
      this.showDismissHint = false;
      this.edgeKind = null;
      this.gestureDecided = false;
      this.edgeDx = 0;
      this.edgeDy = 0;
      this.applyImgTransform();
      mutations.setNavigationGestureHint({});
      setTimeout(() => {
        this.gestureSnapBack = false;
        this.applyImgTransform();
      }, 240);
    },
    resetEdgeGestureImmediate() {
      this.edgeKind = null;
      this.edgeGestureActive = false;
      this.gestureDecided = false;
      this.edgeDx = 0;
      this.edgeDy = 0;
      this.dragOffsetX = 0;
      this.dragOffsetY = 0;
      this.showNavHint = false;
      this.showDismissHint = false;
      this.gestureSnapBack = false;
      this.dismissFlashActive = false;
      mutations.setNavigationGestureHint({});
    },
    finishEdgeGesture() {
      if (this.scale !== 1) {
        this.resetEdgeGestureImmediate();
        this.applyImgTransform();
        return;
      }
      let kind = this.edgeKind;
      if (!kind) {
        const ax = Math.abs(this.edgeDx);
        const ay = Math.abs(this.edgeDy);
        if (ax < this.edgeHintPx && ay < this.edgeHintPx) {
          if (this.navigationGestureAllowed) {
            mutations.toggleNavigationChrome();
          }
          this.snapBackEdgeGesture();
          return;
        }
        kind = ax >= ay ? 'horizontal' : 'vertical-dismiss';
      }
      if (kind === 'horizontal') {
        if (this.edgeDx >= this.edgeCommitX && this.hasImagePrevious) {
          this.$emit('navigate-previous');
          this.resetEdgeGestureImmediate();
          this.applyImgTransform();
          return;
        }
        if (this.edgeDx <= -this.edgeCommitX && this.hasImageNext) {
          this.$emit('navigate-next');
          this.resetEdgeGestureImmediate();
          this.applyImgTransform();
          return;
        }
      } else if (kind === 'vertical-dismiss') {
        if (this.edgeDy >= this.edgeCommitY) {
          this.dismissFlashActive = true;
          this.showDismissHint = true;
          this.dragOffsetX = 0;
          this.dragOffsetY = 0;
          this.edgeKind = null;
          this.gestureDecided = false;
          this.applyImgTransform();
          this.syncNavigationGestureHintToStore();
          setTimeout(() => {
            this.$emit('close-preview');
          }, 120);
          setTimeout(() => {
            this.dismissFlashActive = false;
            this.showDismissHint = false;
            mutations.setNavigationGestureHint({});
          }, 420);
          return;
        }
      }
      this.snapBackEdgeGesture();
    },
    teardownEdgeMouseListeners() {
      document.removeEventListener('mousemove', this.onEdgeMouseMove, true);
      document.removeEventListener('mouseup', this.onEdgeMouseUp, true);
      this.edgeMouseActive = false;
    },
    onEdgeMouseMove(event) {
      if (!this.edgeMouseActive || this.scale !== 1) {
        return;
      }
      this.edgeDx = event.clientX - this.edgeStartX;
      this.edgeDy = event.clientY - this.edgeStartY;
      this.decideEdgeKind();
      this.applyEdgeVisuals();
      event.preventDefault();
    },
    onEdgeMouseUp(event) {
      if (!this.edgeMouseActive) {
        return;
      }
      this.teardownEdgeMouseListeners();
      this.edgeDx = event.clientX - this.edgeStartX;
      this.edgeDy = event.clientY - this.edgeStartY;
      this.finishEdgeGesture();
      event.preventDefault();
    },
    setCenter() {
      const container = this.$refs.container;
      const img = this.$refs.imgex;
      if (!container || !img?.clientWidth || !img?.clientHeight) {
        return;
      }
      this.position.relative = { x: 0, y: 0 };
      this.position.center.x = Math.floor((container.clientWidth - img.clientWidth) / 2);
      this.position.center.y = Math.floor((container.clientHeight - img.clientHeight) / 2);
      this.resetEdgeGestureImmediate();
      this.applyImgTransform();
    },
    mousedownStart(event) {
      if (event.button !== 0) return;
      if (this.scale === 1) {
        this.teardownEdgeMouseListeners();
        this.edgeMouseActive = true;
        this.edgeStartX = event.clientX;
        this.edgeStartY = event.clientY;
        this.edgeStartClientX = event.clientX;
        this.edgeDx = 0;
        this.edgeDy = 0;
        this.edgeKind = null;
        this.gestureDecided = false;
        document.addEventListener('mousemove', this.onEdgeMouseMove, true);
        document.addEventListener('mouseup', this.onEdgeMouseUp, true);
        event.preventDefault();
        return;
      }
      this.lastX = null;
      this.lastY = null;
      this.inDrag = true;
      this.zoomMouseMoved = false;
      this.cancelZoomTapNavToggle();
      this.zoomMouseStartX = event.clientX;
      this.zoomMouseStartY = event.clientY;
      event.preventDefault();
    },
    mouseMove(event) {
      if (event.button !== 0) return;
      if (this.scale > 1 && this.inDrag) {
        if (event.movementX !== 0 || event.movementY !== 0) {
          this.zoomMouseMoved = true;
        }
        this.doMove(event.movementX, event.movementY);
        event.preventDefault();
      }
    },
    mouseUp(event) {
      if (event.button !== 0) return;
      if (this.scale > 1) {
        if (!this.zoomMouseMoved) {
          this.tryToggleNavOnZoomedTap(
            this.zoomMouseStartX,
            this.zoomMouseStartY,
            event.clientX,
            event.clientY,
          );
        }
        this.inDrag = false;
        event.preventDefault();
      }
    },
    touchStart(event) {
      this.lastX = null;
      this.lastY = null;
      this.lastTouchDistance = null;
      if (event.targetTouches.length >= 2) {
        this.pinchActive = true;
        this.resetEdgeGestureImmediate();
        this.applyImgTransform();
        event.preventDefault();
        return;
      }
      if (event.targetTouches.length === 1 && this.scale === 1) {
        const touch = event.targetTouches[0];
        this.edgeGestureActive = true;
        this.edgeStartX = touch.pageX;
        this.edgeStartY = touch.pageY;
        this.edgeStartClientX = touch.clientX;
        this.edgeDx = 0;
        this.edgeDy = 0;
        this.edgeKind = null;
        this.gestureDecided = false;
      } else if (event.targetTouches.length === 1 && this.scale > 1) {
        this.cancelZoomTapNavToggle();
        const touch = event.targetTouches[0];
        this.zoomTapStartX = touch.pageX;
        this.zoomTapStartY = touch.pageY;
        this.zoomTapMoved = false;
      } else {
        this.resetEdgeGestureImmediate();
        this.applyImgTransform();
      }
      // Sequential single-finger taps within 300ms → double-tap zoom
      // (@dblclick is unreliable on mobile because touchend preventDefault blocks click synthesis)
      if (event.targetTouches.length === 1) {
        setTimeout(() => {
          this.touches = 0;
        }, 300);
        this.touches++;
        if (this.touches > 1) {
          this.cancelZoomTapNavToggle();
          // zoomAuto may set scale back to 1 before touchend; do not treat that
          // touchend as an edge swipe (stale edgeStart would navigate).
          this.edgeGestureActive = false;
          this.zoomAuto(event);
          event.preventDefault();
        }
      }
      if (this.scale > 1 || event.targetTouches.length >= 2) {
        event.preventDefault();
      }
    },
    zoomAuto(event) {
      switch (this.scale) {
        case 1:
          this.scale = 2;
          break;
        case 2:
          this.scale = 4;
          break;
        default:
          this.scale = 1;
          this.setCenter();
          break;
      }
      this.setZoom();
      event.preventDefault();
    },
    touchMove(event) {
      // Default is prevented via @touchmove.prevent so the browser cannot steal
      // vertical drags (pull-to-refresh) before our edge-gesture thresholds.
      if (event.targetTouches.length === 2) {
        if (!this.pinchActive) {
          this.pinchActive = true;
          this.resetEdgeGestureImmediate();
          this.applyImgTransform();
        }
        this.moveDisabled = true;
        clearTimeout(this.disabledTimer);
        this.disabledTimer = setTimeout(() => (this.moveDisabled = false), this.moveDisabledTime);

        const p1 = event.targetTouches[0];
        const p2 = event.targetTouches[1];
        const touchDistance = Math.hypot(p2.pageX - p1.pageX, p2.pageY - p1.pageY);

        if (!this.lastTouchDistance) {
          this.lastTouchDistance = touchDistance;
          return;
        }
        let newScale = this.scale + (touchDistance - this.lastTouchDistance) / (this.$refs.imgex.width / 5);
        newScale = Math.max(this.minScale, Math.min(this.maxScale, newScale));
        if (newScale !== this.scale) {
          this.scale = newScale;
        }
        this.lastTouchDistance = touchDistance;
        this.setZoom();
        return;
      }
      if (event.targetTouches.length === 1 && this.scale === 1 && !this.pinchActive) {
        const touch = event.targetTouches[0];
        this.edgeDx = touch.pageX - this.edgeStartX;
        this.edgeDy = touch.pageY - this.edgeStartY;
        this.decideEdgeKind();
        this.applyEdgeVisuals();
        return;
      }
      if (event.targetTouches.length === 1 && this.scale > 1) {
        if (this.moveDisabled) return;
        const touch = event.targetTouches[0];
        const ax = Math.abs(touch.pageX - this.zoomTapStartX);
        const ay = Math.abs(touch.pageY - this.zoomTapStartY);
        if (ax > 10 || ay > 10) {
          this.zoomTapMoved = true;
        }
        if (this.lastX === null) {
          this.lastX = touch.pageX;
          this.lastY = touch.pageY;
          return;
        }
        const x = touch.pageX - this.lastX;
        const y = touch.pageY - this.lastY;
        this.lastX = touch.pageX;
        this.lastY = touch.pageY;
        this.doMove(x, y);
      }
    },
    doMove(x, y) {
      this.position.relative.x += x;
      this.position.relative.y += y;
      this.applyImgTransform();
    },
    wheelMove(event) {
      event.preventDefault()
      this.scale += -Math.sign(event.deltaY) * this.zoomStep;
      this.setZoom();
    },
    setZoom() {
      this.scale = Math.max(this.minScale, Math.min(this.maxScale, this.scale));
      if (this.scale === 1) {
        this.position.relative = { x: 0, y: 0 };
        this.resetEdgeGestureImmediate();
      }
      this.applyImgTransform();
    },
    pxStringToNumber(style) {
      return +style.replace("px", "");
    },
    touchEnd(event) {
      if (this.pinchActive) {
        if (event.touches.length === 0) {
          this.pinchActive = false;
          this.resetEdgeGestureImmediate();
          this.applyImgTransform();
        }
        event.preventDefault();
        return;
      }
      // Only finish edge gestures that started at scale 1. Double-tap zoom-out
      // sets scale to 1 on touchstart; without this guard touchend would treat
      // stale edgeStart coords as a swipe and navigate.
      if (this.scale === 1 && this.edgeGestureActive && event.changedTouches.length > 0) {
        const t = event.changedTouches[0];
        this.edgeDx = t.pageX - this.edgeStartX;
        this.edgeDy = t.pageY - this.edgeStartY;
        this.finishEdgeGesture();
        event.preventDefault();
      } else if (this.scale > 1 && event.changedTouches.length > 0) {
        if (!this.zoomTapMoved) {
          const t = event.changedTouches[0];
          this.tryToggleNavOnZoomedTap(
            this.zoomTapStartX,
            this.zoomTapStartY,
            t.pageX,
            t.pageY,
          );
        }
        event.preventDefault();
      }
      this.edgeGestureActive = false;
    },
  },
  watch: {
    src: async function (newSrc) {
      if (!newSrc) {
        mutations.setLoading("preview-img", false);
        return;
      }

      // Clear any existing timeout
      if (this.loadTimeout) {
        clearTimeout(this.loadTimeout);
        this.loadTimeout = null;
      }

      // Reset and reload when src changes
      this.viewTokenRetried = false;
      this.fullImageLoaded = false;
      this.imageLoaded = false;
      this.isTiff = this.checkIfTiff(newSrc);
      this.syncThumbnailBlob();

      // Cache check happens automatically via thumbnailUrl computed property

      // Always load the real image
      if (this.isTiff) {
        this.decodeTiff(newSrc);
      }

      this.scale = 1;
      this.position.relative = { x: 0, y: 0 };
      this.resetEdgeGestureImmediate();
      this.applyImgTransform();

      if (!this.isTiff) {
        await this.$nextTick();
        this.loadFullImage();
        // Set a timeout to handle cases where image never loads
        this.loadTimeout = setTimeout(() => {
          if (!this.fullImageLoaded && !this.imageLoaded) {
            // Show the image even if load event didn't fire (might be partially loaded)
            this.fullImageLoaded = true;
            this.imageLoaded = true;
            mutations.setLoading("preview-img", false);
            this.scheduleSetCenter();
          }
        }, 30000); // 30 second timeout
      }
    },
  },
};
</script>

<style>
.image-ex-container {
  width: 100%;
  height: 100%;
  min-height: 0;
  max-width: 100%;
  max-height: 100%;
  overflow: hidden;
  position: relative;
  display: flex;
  justify-content: center;
  /* Block browser pull-to-refresh / overscroll so vertical dismiss & edge gestures win */
  overscroll-behavior: none;
  touch-action: none;
}

.image-ex-img {
  max-width: 100%;
  max-height: 100%;
  position: absolute;
  top: 50%;
  left: 50%;
  /* translate3d tends to composite more reliably than translate with decoded <img> bitmaps */
  transform: translate3d(-50%, -50%, 0);
  object-fit: contain;
}

.image-loading-overlay {
  position: absolute;
  top: 50%;
  left: 50%;
  transform: translate3d(-50%, -50%, 0);
  z-index: 10;
  display: flex;
  align-items: center;
  justify-content: center;
}
</style>
