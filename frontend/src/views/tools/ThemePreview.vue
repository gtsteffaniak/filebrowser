<template>
  <iframe
    ref="frame"
    class="preview-frame"
    :class="{ narrow }"
    sandbox="allow-same-origin"
    referrerpolicy="no-referrer"
    :src="url"
    :title="t('general.preview')"
    @load="initialize"
  ></iframe>
</template>

<script setup lang="ts">
import { useI18n } from "@/i18n/index.ts";
import { onBeforeUnmount, watch, useTemplateRef } from "vue";
import { previewDocumentUrl } from "@/api/themes.ts";
import base from "@/css/components/ThemePreview.css?inline";
import { listingPreviewStyles } from "@/utils/listing/listingPreviewStyles.ts";
import {
  adjustViewModeForSize,
  cycleViewMode,
  viewModeIcon,
  type ViewMode,
} from "@/utils/listing/viewModeCycle.ts";

const props = defineProps<{ css: string; dark: boolean; narrow: boolean; group: string }>();
const { t } = useI18n();
const frame = useTemplateRef<HTMLIFrameElement>("frame");
const url = previewDocumentUrl();
let observer: ResizeObserver | undefined;
let previewViewMode: ViewMode = "list";
let previewGallerySize = 3;
let listingControlsBound = false;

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

function initialize() {
  observer?.disconnect();
  const element = frame.value;
  const doc = element?.contentDocument;
  const style = doc?.getElementById("preview-base");
  if (!element || !doc || !style) return;
  listingControlsBound = false;
  for (const font of document.fonts) {
    doc.fonts.add(font);
  }
  style.textContent = base;
  update();
  selectGroup();
  bindListingControls(doc);
  bindPasswordToggle(doc);
  applyListingPreview(doc);
  observer = new ResizeObserver(() => {
    applyListingPreview(doc);
    element.style.height = `${Math.ceil(doc.body.getBoundingClientRect().height)}px`;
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
}

watch(() => props.group, selectGroup);
watch(() => [props.css, props.dark], update);
onBeforeUnmount(() => observer?.disconnect());
</script>

<style scoped>
.preview-frame {
  display: block;
  width: 100%;
  min-height: 100%;
  border: 0;
  margin: auto;
}
.narrow {
  width: min(22.5rem, 94%);
  min-height: calc(100% - 1.5rem);
  margin-block: 0.75rem;
  outline: 1px solid var(--divider);
  border-radius: var(--borderRadius);
}
</style>