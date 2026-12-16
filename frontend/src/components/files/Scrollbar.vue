<template>
  <div class="scroll-wrapper" :class="{ 'halloween-theme': eventTheme === 'halloween' }" ref="wrapper">
    <slot />
    <div
      class="custom-scrollbar"
      ref="scrollbar"
      :class="{ ready: isReady, visible: isVisible && canScroll && showScrollbar }"
      @mouseenter="handleMouseEnter"
      @mouseleave="handleMouseLeave"
    >
      <div
        class="thumb no-select"
        ref="thumb"
        :class="{ ready: isReady, visible: isVisible && canScroll && showScrollbar }"
        @mousedown="startDrag"
        @touchstart.passive="startDrag"
      >
        <div v-if="isNotListing" class="thumb-letters">
          <hr />
        </div>
        <div v-else class="thumb-letters no-select">
          <i class="material-symbols" :class="{ 'primary-icons': thumbIcon === 'push_pin' || isFolder }">
            {{ thumbIcon }}
          </i>
        </div>
      </div>
      <div :class="{ hidden: isNotListing }" class="thumb-section-id no-select" ref="sectionId">
        <span>{{ letter() }}</span>
      </div>
    </div>
  </div>
</template>

<script>
import { state, mutations, getters } from "@/store/index.ts";
import { eventBus } from "@/store/eventBus.ts";
import { isHtmlMimeType } from "@/utils/files/mimetype.js";

const offsetFromBottomListing = 110;
const offsetFromBottomFull = 75;
const offsetFromBottomEmbedded = 12;

export default {
  name: "Scrollbar",
  props: {
    // to bypass the currentView for the editor split-view where currentView is editor
    forceEnabled: {
      type: Boolean,
      default: false,
    },
  },
  data() {
    return {
      isDragging: false,
      isHovering: false,
      startY: 0,
      startScrollTop: 0,
      scrollTimeout: null,
      isReady: false,
      isVisible: false,
      scrollFrame: null,
      overflowFrame: null,
      canScroll: false,
      resizeObserver: null,
      mutationObserver: null,
      wrapperObserver: null,
      wrapperRect: null,
      readyTimeout: null,
    };
  },
  computed: {
    isScrollable() {
      return getters.isScrollable();
    },
    isNotListing() {
      return getters.currentView() !== "listingView";
    },
    isFolder() {
      return this.category() === "folders";
    },
    eventTheme() {
      return getters.eventTheme();
    },
    thumbIcon() {
      const category = this.category();
      if (category === 'pinned') return 'push_pin';
      return this.isFolder ? 'folder' : 'description';
    },
    showScrollbar() {
      if (this.forceEnabled) return true;
      const view = getters.currentView();
      if (view === 'markdownViewer' && isHtmlMimeType(state.req?.type)) return false;
      return view === 'listingView' || view === 'settings' || view === 'tools' || view === 'markdownViewer';
    },
  },
  methods: {
    getBottomOffset() {
      if (this.forceEnabled) return offsetFromBottomEmbedded;
      return getters.showStatusBar() ? offsetFromBottomListing : offsetFromBottomFull;
    },
    handleResize() {
      if (!this.isReady) return;
      // Force scroll event to re-compute thumb position
      const content = this.$refs.wrapper;
      this.updateThumbPosition(content.scrollTop);
      this.updateScrollableContent();
    },
    category() {
      return state.listing.category;
    },
    letter() {
      return state.listing.letter;
    },
    handleMouseEnter() {
      if (!this.showScrollbar || !this.canScroll) return;
      this.isHovering = true;
      this.isVisible = true;
      this.clearHideTimeout();
    },
    handleMouseLeave() {
      this.isHovering = false;
      this.scheduleHide();
    },
    clearHideTimeout() {
      if (this.scrollTimeout) {
        clearTimeout(this.scrollTimeout);
        this.scrollTimeout = null;
      }
    },
    scheduleHide() {
      this.clearHideTimeout();
      this.scrollTimeout = setTimeout(() => {
        if (!this.isDragging && !this.isHovering) {
          this.isVisible = false;
          if (!this.forceEnabled) {
            mutations.updateListing({ ...state.listing, scrolling: false });
          }
        }
      }, 800);
    },
    handleMouseMove(e) {
      if (!this.showScrollbar || !this.canScroll) return;
      const bounds = this.wrapperRect ?? this.$refs.wrapper.getBoundingClientRect();
      const relativeX = e.clientX - bounds.left;
      if (relativeX >= bounds.width - 64) {
        this.isVisible = true;
        this.scheduleHide();
      }
    },
    updateThumbPosition(scrollTop) {
      if (!this.showScrollbar || !this.canScroll) return;
      const content = this.$refs.wrapper;
      const scrollbar = this.$refs.scrollbar;
      const thumb = this.$refs.thumb;
      const sectionId = this.$refs.sectionId;
      const scrollableHeight = content.scrollHeight - content.clientHeight;
      if (scrollableHeight <= 0) return;
      const scrollRatio = scrollTop / scrollableHeight;
      const thumbHeight = thumb.clientHeight;
      const maxThumbTop = scrollbar.clientHeight - thumbHeight - this.getBottomOffset();
      const thumbPosition = scrollRatio * maxThumbTop;

      thumb.style.transform = `translateY(${thumbPosition}px)`;
      sectionId.style.transform = `translateY(${thumbPosition}px)`;
    },
    handleScroll() {
      if (!this.isReady) return;
      if (!this.showScrollbar || !this.canScroll || this.scrollFrame) return;
      // Use requestAnimationFrame to throttle updates
      this.scrollFrame = requestAnimationFrame(() => {
        const content = this.$refs.wrapper;
        this.isVisible = true;
        this.scheduleHide();
        this.updateThumbPosition(content.scrollTop);
        if (this.forceEnabled) {
          this.scrollFrame = null;
          return;
        }
        mutations.setPreviewSource("");
        const scrollRatio = Math.trunc(
          (content.scrollTop / (content.scrollHeight - content.clientHeight)) * 100
        );
        // replace state.listing only when something changed
        const scrollTop = content.scrollTop;
        if (
          !state.listing.scrolling ||
          state.listing.scrollRatio !== scrollRatio ||
          state.listing.listingScrollTop !== scrollTop
        ) {
          mutations.updateListing({
            ...state.listing,
            scrolling: true,
            scrollRatio,
            listingScrollTop: scrollTop,
          });
        }
        this.scrollFrame = null;
      });
    },
    startDrag(e) {
      if (!this.showScrollbar || !this.canScroll) return;
      const clientY = e.touches ? e.touches[0].clientY : e.clientY;
      this.isDragging = true;
      this.startY = clientY;
      this.startScrollTop = this.$refs.wrapper.scrollTop;
      this.clearHideTimeout();
      document.addEventListener("mousemove", this.onDrag, { passive: true });
      document.addEventListener("mouseup", this.stopDrag);
      document.addEventListener("touchmove", this.onDrag, { passive: true });
      document.addEventListener("touchend", this.stopDrag);
    },
    onDrag(e) {
      if (!this.isDragging) return;
      const clientY = e.touches ? e.touches[0].clientY : e.clientY;
      const content = this.$refs.wrapper;
      const scrollbar = this.$refs.scrollbar;
      const thumb = this.$refs.thumb;

      const deltaY = clientY - this.startY;
      const scrollableHeight = content.scrollHeight - content.clientHeight;
      const offsetFromBottom = this.getBottomOffset();
      const scrollbarHeight = scrollbar.clientHeight - thumb.clientHeight - offsetFromBottom;
      const scrollRatio = scrollableHeight / scrollbarHeight;

      let newScrollTop = this.startScrollTop + deltaY * scrollRatio;

      // Clamp scrollTop within bounds
      newScrollTop = Math.max(0, Math.min(newScrollTop, scrollableHeight));
      content.scrollTop = newScrollTop;

      this.updateThumbPosition(newScrollTop);
    },
    stopDrag() {
      this.isDragging = false;
      this.scheduleHide();
      document.removeEventListener("mousemove", this.onDrag);
      document.removeEventListener("mouseup", this.stopDrag);
      document.removeEventListener("touchmove", this.onDrag);
      document.removeEventListener("touchend", this.stopDrag);
    },
    observeMutations() {
      if (!this.mutationObserver) return;
      const options = { childList: true, subtree: true, characterData: true };
      if (this.isNotListing) {
        options.attributes = true;
        options.attributeFilter = ['style', 'class'];
      }
      this.mutationObserver.observe(this.$refs.wrapper, options);
    },
    updateScrollableContent() {
      if (this.overflowFrame) return;
      this.overflowFrame = requestAnimationFrame(() => {
        this.overflowFrame = null;
        const wrapper = this.$refs.wrapper;
        if (!wrapper) return;
        const isOverflowing = wrapper.scrollHeight > wrapper.clientHeight;
        if (this.canScroll !== isOverflowing) {
          this.canScroll = isOverflowing;
          if (!isOverflowing) this.isVisible = false;
        }
        this.wrapperRect = wrapper.getBoundingClientRect();
      });
    },
  },
  mounted() {
    this.readyTimeout = setTimeout(() => {
      this.isReady = true;
    }, 100);
    this.$refs.wrapper.addEventListener("mousemove", this.handleMouseMove, { passive: true });
    this.$refs.wrapper.addEventListener("scroll", this.handleScroll, { passive: true });
    window.addEventListener("resize", this.handleResize);
    this.resizeObserver = new ResizeObserver(() => this.updateScrollableContent());
    this.resizeObserver.observe(this.$refs.wrapper);

    this.mutationObserver = new MutationObserver((records) => {
      const scrollbarEl = this.$refs.scrollbar;
      const relevant = records.some((r) => {
        if (scrollbarEl?.contains(r.target)) return false;
        return r.type !== "attributes" || !r.target.classList?.contains("listing-item");
      });
      if (relevant) this.updateScrollableContent();
    });
    this.observeMutations();
    // Attribute changes on the wrapper itself are always watched.
    this.wrapperObserver = new MutationObserver(() => this.updateScrollableContent());
    this.wrapperObserver.observe(this.$refs.wrapper, { attributes: true, attributeFilter: ['style', 'class'] });
    // the listinh reports its own size changes, so item class/style isn't observed there
    eventBus.on("scrollContentResized", this.updateScrollableContent);
    this.updateScrollableContent();
  },
  watch: {
    isNotListing() {
      this.observeMutations();
      this.updateScrollableContent();
    },
  },
  beforeUnmount() {
    eventBus.off("scrollContentResized", this.updateScrollableContent);
    this.wrapperObserver?.disconnect();
    clearTimeout(this.readyTimeout);
    this.clearHideTimeout();
    document.removeEventListener("mousemove", this.onDrag);
    document.removeEventListener("mouseup", this.stopDrag);
    document.removeEventListener("touchmove", this.onDrag);
    document.removeEventListener("touchend", this.stopDrag);
    // Cancel any pending animation frame
    if (this.scrollFrame) {
      cancelAnimationFrame(this.scrollFrame);
    }
    if (this.overflowFrame) {
      cancelAnimationFrame(this.overflowFrame);
    }
    window.removeEventListener("resize", this.handleResize);
    this.$refs.wrapper.removeEventListener("mousemove", this.handleMouseMove);
    this.$refs.wrapper.removeEventListener("scroll", this.handleScroll);
    if (this.resizeObserver) {
      this.resizeObserver.disconnect();
    }
    if (this.mutationObserver) {
      this.mutationObserver.disconnect();
    }
  },
};
</script>

<style scoped>
.scroll-wrapper {
  position: relative;
  width: 100%;
  height: 100%;
}

.custom-scrollbar {
  position: absolute;
  top: 0;
  right: 0;
  height: 100%;
  display: none;
  width: 2em;
  z-index: 1000;
  pointer-events: none;
  transition: right 0.25s ease;
}

.custom-scrollbar.ready {
  display: block;
}

.thumb.ready {
  display: flex;
}

.thumb.visible {
  right: 0.25em;
}

.thumb {
  right: -5em;
  display: none;
  border: var(--borderWidth) solid var(--background);
  position: fixed;
  top: 4em;
  height: 6em;
  border-radius: 1em;
  cursor: pointer;
  pointer-events: auto;
  touch-action: none;
  justify-content: center;
  align-items: center;
  transition: right 0.25s ease, opacity 0.2s;
  z-index: 1001;
}

.thumb-letters {
  width: 2em;
  height: 2em;
  border-radius: 3em;
  color: var(--textPrimary);
  font-size: 1em;
  display: flex;
  justify-content: center;
  align-items: center;
  pointer-events: none;
}

.thumb-section-id {
  top: 5.5em;
  right: 3em;
  width: 3em;
  height: 2.75em;
  border-radius: 3em;
  font-size: 1em;
  justify-content: center;
  align-items: center;
  pointer-events: none;
  transition: opacity 0.2s;
  position: fixed;
  display: none;
  z-index: 1001;
}

.thumb, .thumb-section-id {
  background-color: var(--panel-bg);
  backdrop-filter: var(--panel-blur);
  border: var(--borderWidth) solid var(--background);
}

.custom-scrollbar.visible .thumb-section-id {
  display: flex;
}

</style>
