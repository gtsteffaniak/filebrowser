<template>
  <div ref="viewport" class="preview-viewport">
    <button
      v-if="fullscreen"
      type="button"
      class="action preview-exit"
      :aria-label="t('player.exitFullscreen')"
      :title="t('player.exitFullscreen')"
      @click="toggleFullscreen"
    >
      <i class="material-symbols">fullscreen_exit</i>
    </button>
    <div
      class="preview-device"
      :class="{ narrow }"
      :style="{ width: `${device.width * device.scale}px`, height: `${device.height * device.scale}px`, '--preview-scale': String(device.scale) }"
    >
      <iframe
        ref="frame"
        :key="url"
        class="preview-frame"
        :style="{ width: `${device.width}px`, height: `${device.height}px` }"
        sandbox="allow-same-origin"
        referrerpolicy="no-referrer"
        :src="url"
        :title="t('general.preview')"
        @load="initialize"
      ></iframe>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from "@/i18n/index.ts";
import { computed, onBeforeUnmount, onMounted, ref, watch, useTemplateRef } from "vue";
import { getters } from "@/store/index.ts";
import { previewDocumentUrl } from "@/api/themes.ts";
import { loadFullIcons } from "@/utils/ui/loadFullIcons.ts";
import base from "@/css/components/ThemePreview.css?inline";
import { listingPreviewStyles } from "@/utils/listing/listingPreviewStyles.ts";
import {
  adjustViewModeForSize,
  cycleViewMode,
  viewModeIcon,
  type ViewMode,
} from "@/utils/listing/viewModeCycle.ts";

const props = defineProps<{ css: string; dark: boolean; narrow: boolean; group: string; systemThemeId?: string }>();
const { t } = useI18n();
const frame = useTemplateRef<HTMLIFrameElement>("frame");
const url = computed(() => previewDocumentUrl(props.systemThemeId));
let observer: ResizeObserver | undefined;
let previewViewMode: ViewMode = "normal";
let previewGallerySize = 5;
let listingControlsBound = false;
const viewport = useTemplateRef<HTMLElement>("viewport");
const device = ref({ width: 1280, height: 800, scale: 1 });
let viewportObserver: ResizeObserver | undefined;

const fullscreen = ref(false);

function measure() {
  const pane = viewport.value;
  if (!pane?.clientWidth || !pane.clientHeight) return;
  if (!props.narrow) {
    // Fills the pane, but never goes to mobile view.
    const width = Math.max(pane.clientWidth, 769);
    const scale = pane.clientWidth / width;
    device.value = { width, height: pane.clientHeight / scale, scale };
    return;
  }
  const mobile = getters.isMobile();
  const width = mobile ? window.innerWidth : 390;
  const height = mobile ? window.innerHeight : 844;
  const gap = fullscreen.value ? 0 : 24;
  const scale = Math.min(1, (pane.clientWidth - gap) / width, (pane.clientHeight - gap) / height);
  device.value = { width, height, scale };
}

function toggleFullscreen() {
  if (document.fullscreenElement) void document.exitFullscreen();
  else void viewport.value?.requestFullscreen();
}

function syncFullscreen() {
  fullscreen.value = !!viewport.value && document.fullscreenElement === viewport.value;
  measure();
}

defineExpose({ toggleFullscreen });

function listingEl(doc: Document) {
  return doc.querySelector<HTMLElement>('[data-sample="files"] .listing-items');
}

function applyListingPreview(doc: Document) {
  const listing = listingEl(doc);
  if (!listing) return;
  const modes = ["list", "compact", "normal", "icons", "gallery"] as const;
  for (const mode of modes) listing.classList.toggle(mode, mode === previewViewMode);
  const main = doc.querySelector<HTMLElement>("#main");
  const width = main?.clientWidth || doc.documentElement.clientWidth;
  const styles = listingPreviewStyles(previewViewMode, previewGallerySize, width);
  for (const [key, value] of Object.entries(styles)) {
    listing.style.setProperty(key, value);
  }
  const slider = doc.querySelector<HTMLInputElement>("#preview-gallery-size");
  if (slider && slider.value !== String(previewGallerySize)) slider.value = String(previewGallerySize);
  const switchBtn = doc.querySelector<HTMLElement>("#preview-switch-view");
  const icon = switchBtn?.querySelector("i");
  if (icon) icon.textContent = viewModeIcon(previewViewMode);
  if (switchBtn) switchBtn.setAttribute("aria-label", t("buttons.switchView"));
}

function bindListingControls(doc: Document) {
  if (listingControlsBound) return;
  listingControlsBound = true;
  for (const link of doc.querySelectorAll("#breadcrumbs a[href]")) {
    link.addEventListener("click", e => e.preventDefault());
  }
  const switchBtn = doc.querySelector<HTMLElement>("#preview-switch-view");
  switchBtn?.addEventListener("click", () => {
    previewViewMode = cycleViewMode(previewViewMode, previewGallerySize);
    applyListingPreview(doc);
  });
  const slider = doc.querySelector<HTMLInputElement>("#preview-gallery-size");
  if (slider) {
    slider.value = String(previewGallerySize);
    slider.addEventListener("input", () => {
      previewGallerySize = Number.parseInt(slider.value, 10);
      previewViewMode = adjustViewModeForSize(previewViewMode, previewGallerySize);
      applyListingPreview(doc);
    });
  }
}

function bindPasswordToggle(doc: Document) {
  const input = doc.querySelector<HTMLInputElement>("#share-password");
  const button = input?.nextElementSibling;
  button?.addEventListener("click", () => {
    if (!input) return;
    const show = input.type === "password";
    input.type = show ? "text" : "password";
    const icon = button.querySelector("i");
    if (icon) icon.textContent = show ? "visibility_off" : "visibility";
  });
}

function fontFaceRules() {
  return Array.from(document.styleSheets)
    .flatMap(sheet =>
      Array.from(sheet.cssRules)
        .filter(rule => rule instanceof CSSFontFaceRule)
        .map(rule =>
          rule.cssText.replace(/url\("([^"]+)"\)/g, (_match: string, path: string) =>
            `url("${new URL(path, sheet.href ?? document.baseURI).href}")`,
          ),
        ),
    )
    .join("\n");
}

function initialize() {
  observer?.disconnect();
  const element = frame.value;
  const doc = element?.contentDocument;
  const style = doc?.getElementById("preview-base");
  if (!element || !doc || !style) return;
  listingControlsBound = false;
  style.textContent = `${fontFaceRules()}\n${base}`;
  void loadFullIcons().then(() => {
    doc.documentElement.classList.toggle("icons-full", document.documentElement.classList.contains("icons-full"));
  });
  update();
  selectGroup();
  bindListingControls(doc);
  bindPasswordToggle(doc);
  applyListingPreview(doc);
  observer = new ResizeObserver(() => {
    applyListingPreview(doc);
  });
  observer.observe(doc.body);
}

function update() {
  const doc = frame.value?.contentDocument;
  const style = doc?.getElementById("user-theme");
  if (!doc || !style) return;
  doc.documentElement.classList.toggle("dark-mode", props.dark);
  doc.documentElement.style.colorScheme = props.dark ? "dark" : "light";
  style.textContent = props.css;
}

function selectGroup() {
  const doc = frame.value?.contentDocument;
  for (const section of doc?.querySelectorAll<HTMLElement>("[data-sample]") ?? []) {
    section.hidden = props.group !== "all" && section.dataset.sample !== props.group;
  }
  doc?.defaultView?.scrollTo(0, 0);
}

watch(() => props.group, selectGroup);
watch(() => [props.css, props.dark], update);
watch(() => props.narrow, measure);
onMounted(() => {
  document.addEventListener("fullscreenchange", syncFullscreen);
  viewportObserver = new ResizeObserver(measure);
  if (viewport.value) viewportObserver.observe(viewport.value);
});
onBeforeUnmount(() => {
  observer?.disconnect();
  viewportObserver?.disconnect();
  document.removeEventListener("fullscreenchange", syncFullscreen);
});
</script>

<style scoped>
.preview-viewport {
  display: flex;
  position: relative;
  height: 100%;
  overflow: hidden;
  background: var(--background);
}

.preview-exit {
  position: absolute;
  top: 0.5rem;
  right: 0.5rem;
  z-index: 1;
  background: var(--surfaceSecondary);
  border-radius: var(--borderRadius);
}

.preview-device {
  flex: none;
  margin: auto;
  overflow: hidden;
}

.preview-frame {
  display: block;
  border: 0;
  transform-origin: top left;
  zoom: var(--preview-scale, 1);
}

@supports not (zoom: 1) {
  .preview-frame {
    transform: scale(var(--preview-scale, 1));
  }
}

.narrow {
  outline: 1px solid var(--divider);
  border-radius: var(--borderRadius);
}
</style>
