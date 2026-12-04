<template>
  <Teleport :to="fullscreenHost || 'body'" :disabled="!fullscreenHost">
  <div class="popup-preview" data-interactive v-show="sourceInfo" ref="popup" :style="popupStyle"
    :class="{ 'popup-preview--3d': sourceInfo && sourceInfo.type === '3d', 'popup-preview--text': sourceInfo && sourceInfo.type === 'text' }">
    <div v-if="sourceInfo && sourceInfo.type === '3d' && sourceInfo.fbdata" class="popup-preview__3d">
      <ThreeJs
        :key="sourceInfo.path"
        :fbdata="sourceInfo.fbdata"
        :is-thumbnail="true"
      />
    </div>
    <div v-else-if="sourceInfo && sourceInfo.type === 'text' && sourceInfo.textUrl" class="popup-preview__text">
      <TextPreview
        :key="sourceInfo.path"
        :url="sourceInfo.textUrl"
        :modified="sourceInfo.modified"
        @load-error="onTextError"
      />
    </div>
    <img v-else-if="sourceInfo?.url" :src="sourceInfo.url" :alt="$t('profileSettings.popupPreview')" @load="onImageLoad" />
  </div>
  </Teleport>
</template>

<script>
import { createAsyncComponent } from "@/utils/browser/asyncComponent.js";
import { state, getters, mutations } from "@/store/index.ts";
import { setImageLoaded } from "@/utils/cache/imageCache.ts";
import { useFullscreen } from "@/composables/preview/useFullscreen.ts";

export default {
  name: "PopupPreview",
  setup() {
    return { fullscreenHost: useFullscreen() };
  },
  components: {
    ThreeJs: createAsyncComponent(() => import('@/views/files/ThreeJs.vue')),
    TextPreview: createAsyncComponent(() => import('@/components/files/preview/TextPreview.vue')),
  },
  data() {
    return {
      popupStyle: {
        top: "0px",
        left: "0px",
      },
      cursorX: 0,
      cursorY: 0,
      rafId: null,
    };
  },
  watch: {
    async sourceInfo(newVal) {
      if (newVal) {
        await this.$nextTick();
        this.positionPopup();
      }
    },
  },
  computed: {
    sourceInfo() {
      if (state.multiple) {
        return false;
      }
      return state.popupPreviewSourceInfo;
    },
  },
  mounted() {
    window.addEventListener("mousemove", this.updateCursorPosition);
  },
  beforeUnmount() {
    window.removeEventListener("mousemove", this.updateCursorPosition);
    if (this.rafId !== null) {
      cancelAnimationFrame(this.rafId);
      this.rafId = null;
    }
  },
  methods: {
    onTextError() {
      // Nothing to show if the text preview failed, so close the popup.
      mutations.setPopupPreview(null);
    },
    async onImageLoad() {
      if (!this.sourceInfo || this.sourceInfo.type === "3d") return;
      const { source, path, size, url, modified } = this.sourceInfo;
      // images in motion aren't from the own item image so they're not cached
      if (!url.includes("atPercentage")) {
        setImageLoaded(source, path, size, modified, url);
      }
      if (!getters.isMobile()) {
        await this.$nextTick();
        this.positionPopup();
      }
    },
    updateCursorPosition(event) {
      this.cursorX = event.clientX;
      this.cursorY = event.clientY;
      if (!this.sourceInfo || getters.isMobile() || this.rafId !== null) return;
      this.rafId = requestAnimationFrame(() => {
        this.rafId = null;
        this.positionPopup();
      });
    },
    applyPopupStyle(next) {
      const current = this.popupStyle;
      const nextKeys = Object.keys(next);
      if (nextKeys.length === Object.keys(current).length && nextKeys.every((k) => current[k] === next[k])) {
        return;
      }
      this.popupStyle = next;
    },
    positionPopup() {
      if (!this.sourceInfo) return;
      const popup = this.$refs.popup;
      if (!popup) return;

      const { innerWidth, innerHeight } = window;
      // 3D and text popups have fixed dimensions; img popup sizes to content
      const size3d = 512;
      const hasFixedSize = this.sourceInfo.type === "3d" || this.sourceInfo.type === "text";
      const width = popup.offsetWidth || (hasFixedSize ? size3d : 0);
      const height = popup.offsetHeight || (hasFixedSize ? size3d : 0);
      const padding = 10;
      const minLeft = getters.isSidebarVisible() && !this.fullscreenHost ? 320 : padding;
      const minTop = padding + 100;

      if (getters.isMobile()) {
        this.applyPopupStyle({
          top: "50%",
          left: "5%",
          right: "5%",
          margin: "0 auto",
          "max-width": "90vw",
          "max-height": "75vh",
          transform: "translate(0, -50%)",
        });
        return;
      }

      // Keep popup in frame: right/bottom bounds (padding from edges)
      const maxLeft = innerWidth - width - padding;
      const maxTop = innerHeight - height - padding;

      // Position near cursor (prefer center horizontally)
      let left = this.cursorX - width / 2;
      left = Math.max(minLeft, Math.min(left, maxLeft));
      // If that would push popup off the right, prefer staying in frame
      if (left + width > innerWidth - padding) {
        left = Math.max(padding, innerWidth - width - padding);
      }

      // Prefer below or above cursor based on Y position
      let top;
      const isBottomHalf = this.cursorY > innerHeight / 2;

      if (isBottomHalf) {
        top = this.cursorY - height - padding;
      } else {
        top = this.cursorY + padding;
      }
      // Clamp top so popup stays fully in frame (padding on top and bottom)
      top = Math.max(minTop, Math.min(top, maxTop));
      if (top + height > innerHeight - padding) {
        top = Math.max(padding, innerHeight - height - padding);
      }

      const maxW = Math.min(innerWidth - padding * 2, innerWidth * 0.5);
      const maxH = innerHeight - padding * 2;
      this.applyPopupStyle({
        top: `${top}px`,
        left: `${left}px`,
        "max-width": `${maxW}px`,
        "max-height": `${maxH}px`,
        transform: "none",
      });
    },
  },
};
</script>

<style scoped>
.popup-preview {
  position: fixed;
  pointer-events: none;
  border-radius: var(--borderRadius);
  border-style: solid;
  border-width: 0.2em;
  box-shadow: 0 0 0.5em black;
  border-color: var(--primaryColor);
  overflow: hidden;
  z-index: 1000;
  text-align: start;
  transition: top 0.3s ease-in-out, left 0.3s ease-in-out, right 0.3s ease-in-out,
    margin 0.3s ease-in-out, max-width 0.3s ease-in-out, max-height 0.3s ease-in-out,
    transform 0.3s ease-in-out;
  background: gray;
  display: flex;
  align-items: center;
  justify-content: center;
  /* Fallback if JS hasn't set max dimensions yet */
  max-width: 50vw;
  max-height: 85vh;
}

.popup-preview--3d .popup-preview__3d {
  width: 512px;
  height: 512px;
  min-width: 512px;
  min-height: 512px;
}

.popup-preview__3d :deep(.threejs-viewer) {
  width: 100%;
  height: 100%;
  min-width: 512px;
  min-height: 512px;
}

/* Text popup: a fixed-size page, scaled down on small screens */
.popup-preview--text {
  background: var(--surfacePrimary);
}

/* Square frame, so the preview keeps one shape whatever the content */
.popup-preview__text {
  width: min(512px, 45vw, 75vh);
  height: min(512px, 45vw, 75vh);
}

.popup-preview img {
  pointer-events: none;
  max-width: 100%;
  max-height: 100%;
  width: auto;
  height: auto;
  object-fit: contain;
  display: block;
}
</style>
