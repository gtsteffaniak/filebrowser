<template>
  <PreviewShell>
    <div v-if="isTransitioning" class="preview-loading">
      <LoadingSpinner size="medium" />
    </div>
    <template v-else-if="showImage">
      <ExtendedImage :src="raw" @navigate-previous="navigatePrevious"
        @navigate-next="navigateNext" @close-preview="exitPreviewFromImageGesture" />

      <FloatingActionButton
        v-if="showSlideshowButton"
        icon="slideshow"
        position="top-right"
        :label="t('slideshow.start')"
        @press="openSlideshowOptions"
      />
    </template>
    <div v-else-if="isPdf" class="pdf-wrapper">
      <PreviewNotice
        v-if="usePdfPreviewFallback"
        icon="picture_as_pdf"
        :title="t('files.mobilePdfPreviewHint')"
        :download-url="permissions.download ? downloadUrl : undefined"
      />
      <iframe
        v-else
        allow="web-share"
        class="pdf"
        :src="raw"
        :title="req.name || 'PDF'"
      ></iframe>
    </div>
    <PreviewNotice
      v-else
      icon="feedback"
      :title="t('files.noPreview')"
      :download-url="permissions.download ? downloadUrl : undefined"
    >
      <div v-if="!permissions.download">
        <p> {{ t("files.noDownloadAccess") }} </p>
      </div>
    </PreviewNotice>
  </PreviewShell>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, watch } from "vue";
import { resourcesApi } from "@/api/index.ts";
import LoadingSpinner from "@/components/ui/feedback/LoadingSpinner.vue";
import PreviewNotice from "@/components/files/preview/PreviewNotice.vue";
import PreviewShell from "@/components/files/preview/PreviewShell.vue";
import FloatingActionButton from "@/components/ui/controls/FloatingActionButton.vue";
import { usePreviewNavigation } from "@/composables/preview/usePreviewNavigation.ts";
import { useI18n } from "@/i18n/index.ts";
import { getters, mutations, state } from "@/store/index.ts";
import { createAsyncComponent } from "@/utils/browser/asyncComponent.ts";
import { globalVars } from "@/utils/config/constants.ts";
import { isRawImageMimeType } from "@/utils/files/mimetype.ts";
import { isChromiumBasedBrowser } from "@/utils/browser/userAgent.ts";
import { countMediaInListing } from "@/utils/preview/slideshow.ts";
import { removeTrailingSlash } from "@/utils/files/url.ts";

const ExtendedImage = createAsyncComponent(() => import("@/components/files/preview/ExtendedImage.vue"));

const { t } = useI18n();

const { listing, loadListingContext, updatePreview, selectCurrentItem, navigatePrevious, navigateNext, exitPreviewFromImageGesture } =
  usePreviewNavigation();

const req = computed(() => state.req);
const isTransitioning = computed(() => state.navigation.isTransitioning);
const permissions = computed(() => getters.sourcePermissions());

// Slideshow entry point: images only, and only when the folder has at least two images or videos.
const showSlideshowButton = computed(
  () => previewType.value === "image" && !isTransitioning.value && countMediaInListing(listing.value) >= 2,
);

const previewType = computed(() => {
  if (getters.fileViewingDisabled(state.req.name ?? "")) {
    return "preview";
  }
  return getters.previewType();
});

const pdfConvertable = computed(() => {
  const ext = `.${(state.req.name ?? "").split(".").pop()?.toLowerCase()}`;
  if (state.user.disableViewingExt?.includes(ext)) {
    return false;
  }
  const list: string[] = globalVars.docPreviewExtensions || [];
  return list.includes(ext.slice(1));
});

// Safari: native HEIC in ExtendedImage. Other browsers: converted original when hasPreview.
const isHeicAndViewable = computed(() => state.isSafari || Boolean(state.req?.hasPreview));

const showImage = computed(() => {
  if (getters.fileViewingDisabled(state.req.name ?? "")) {
    return false;
  }
  if (state.req.type === "image/heic" || state.req.type === "image/heif") {
    return isHeicAndViewable.value;
  }
  if (isRawImageMimeType(state.req.type)) {
    return true;
  }
  return previewType.value === "image" || pdfConvertable.value;
});

const isPdf = computed(
  () =>
    !getters.fileViewingDisabled(state.req.name ?? "") &&
    (state.req.type?.toLowerCase() === "application/pdf" || state.req.name?.toLowerCase().endsWith(".pdf") === true),
);
// Skip in-app PDF iframe on mobile Chromium; show open/download fallback instead.
const usePdfPreviewFallback = computed(() => isPdf.value && getters.isMobile() && isChromiumBasedBrowser());

const raw = computed(() => {
  const viewToken = state.req.viewToken;
  const typeHint = state.req.type || state.req.name;
  const isHeicOrHeif = state.req.type === "image/heic" || state.req.type === "image/heif";

  const getRawPreview = isRawImageMimeType(state.req.type);
  // HEIC/HEIF at size=original for non-Safari; Safari full size is resolved in ExtendedImage.
  const getHeicConvertedPreview = isHeicOrHeif && !state.isSafari && state.req?.hasPreview;
  if (pdfConvertable.value || getRawPreview || getHeicConvertedPreview) {
    if (getters.isShare()) {
      const previewPath = removeTrailingSlash(state.req.path);
      return resourcesApi.getPreviewURLPublic(previewPath, "original", state.req.viewToken);
    }
    return `${resourcesApi.getPreviewURL(state.req.source, state.req.path ?? "", state.req.modified)}&size=original`;
  }
  if (getters.isShare()) {
    return resourcesApi.getViewURL(
      state.req.source,
      state.req.path ?? "",
      viewToken,
      {
        path: state.shareInfo.subPath,
        hash: state.shareInfo.hash,
      },
      false,
      typeHint,
    ) ?? undefined;
  }
  return resourcesApi.getViewURL(state.req.source, state.req.path ?? "", viewToken, null, false, typeHint) ?? undefined;
});

const downloadUrl = computed(() => {
  if (getters.isShare()) {
    return resourcesApi.getDownloadURLPublic(
      {
        path: state.shareInfo.subPath,
        hash: state.shareInfo.hash,
      },
      [state.req.path ?? ""],
    );
  }
  return resourcesApi.getDownloadURL(state.req.source, state.req.path ?? "");
});

function openSlideshowOptions() {
  mutations.showPrompt({
    name: "SlideshowOptions",
    props: { startName: state.req.name },
  });
}

let loadOwner = 0;

async function loadPreviewForReq() {
  if (!getters.isLoggedIn() && !getters.isShare()) {
    return;
  }
  const owner = ++loadOwner;
  const path = state.req.path;
  await loadListingContext();

  if (owner !== loadOwner || state.req.path !== path) {
    return;
  }
  await updatePreview(() => owner !== loadOwner || state.req.path !== path);
  if (owner !== loadOwner) {
    return;
  }
  selectCurrentItem();
}

onBeforeUnmount(() => {
  loadOwner += 1;
});

watch(
  () => state.req,
  async () => {
    await loadPreviewForReq();
  },
  { immediate: true },
);
</script>

<style scoped>
.preview-loading {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 100%;
  height: 100%;
}

.pdf-wrapper {
  position: relative;
  width: 100%;
  height: 100%;
}

.pdf-wrapper .pdf {
  width: 100%;
  height: 100%;
  border: 0;
}

.pdf-wrapper .floating-btn {
  background: rgb(0 0 0 / 50%);
  color: white;
}

.pdf-wrapper .floating-btn:hover {
  background: rgb(0 0 0 / 70%);
}
</style>
