<template>
  <div class="media-player">
    <!-- Native playback is not possible: the offer takes the place of the player, which stays mounted but hidden -->
    <PreviewNotice
      v-if="transcodeOffer"
      icon="feedback"
      :title="transcodeOfferTitle"
      :download-url="canDownload ? downloadUrl : undefined"
    >
      <p v-if="showTranscodeOfferDetail" class="transcode-offer-message">{{ transcodeOfferMessage }}</p>
      <ul v-if="showTranscodeSessionList" class="transcode-session-list">
        <li v-for="sess in transcodeOffer.sessions" :key="sess.id">
          {{ sess.fileName || sess.path }}
          <span v-if="sess.source" class="transcode-session-source">{{ `(${sess.source})` }}</span>
        </li>
      </ul>
      <template #actions>
        <button
          v-if="transcodeOffer.mode === 'offer'"
          type="button"
          class="button button--flat preview-action--icon-only"
          :aria-label="t('general.transcode', { suffix: '' })"
          :title="t('general.transcode', { suffix: '' })"
          @click="onStartTranscodeClick"
        >
          <i class="material-symbols">sync</i>
        </button>
      </template>
    </PreviewNotice>
    <div v-if="offerCheckPending" class="av-preview-loading">
      <LoadingSpinner size="medium" />
    </div>
    <div
      v-show="!offerCheckPending && !transcodeOffer"
      class="video-player-container"
      :class="{
        'no-captions': !hasSubtitles,
        'video-player-container--transcode-switching': transcodeSwitchInProgress,
      }"
    >
      <media-i18n :lang="mediaLang">
      <!-- vue-tsc resolves <video-player> to this component (same file name); it is the Video.js element at runtime. -->
      <!-- @vue-ignore -->
      <video-player ref="playerElement" class="video-player-element">
        <VideoSkin>
          <template #time-slider>
            <PlayerTimeSlider ref="timeSlider" :store="player" variant="video" :time-label="!scrubPreviewEnabled" />
          </template>
          <template #settings>
            <PlayerSettingsMenu
              :show-captions="hasSubtitles"
              :caption-size="captionSize"
              :playback-mode="playbackMode"
              :loop="loop"
              :transcode="transcodeMenu"
              @caption-size="onCaptionSize"
              @playback-mode="setPlaybackMode"
              @loop="setLoop"
              @transcode-mode="onTranscodeModeSelect"
            />
          </template>
          <video
            ref="videoElement"
            :type="req.type"
            :src="nativeVideoSrc ?? undefined"
            :poster="artworkUrl"
            :autoplay="videoElementAutoplay"
            @play="handlePlay"
            @error="onVideoPlaybackError"
            @loadedmetadata="onVideoLoadedMetadata"
            playsinline
          >
            <track kind="captions" v-for="sub in subtitlesList" :key="sub.src" :src="sub.src"
              :label="sub.name || subtitleTrackLabel(sub)" :srclang="sub.srclang || sub.language" />
          </video>
          <div
            v-if="videoPlaybackLoading || transcodeSwitchInProgress"
            class="video-loading-overlay"
            :class="{ 'video-loading-overlay--blocking': transcodeSwitchInProgress }"
            :aria-label="transcodeSwitchInProgress ? t('player.transcodeLoading') : undefined"
            aria-hidden="true"
            aria-busy="true"
          >
            <LoadingSpinner size="large" />
          </div>
          <PlayerOverlays
            :toast-visible="toastVisible"
            :toast-icon="toastIcon"
            :toast-message="playbackModeMessage"
            :toast-loop-state="toastType === 'loop' ? (loop !== 'off' ? 'on' : 'off') : undefined"
            :speed-toast-visible="speedToastVisible"
            :speed-toast-message="speedToastMessage"
          />
        </VideoSkin>
      </video-player>
      </media-i18n>
    </div>
    <Teleport :to="fullscreenHost" :disabled="!fullscreenHost">
      <FloatingActionButton
        v-if="!transcodeOffer"
        icon="queue_music"
        :badge="queueCount"
        group="media-controls"
        @press="showQueuePrompt"
        :label="t('player.QueueButtonHint')"
      />
    </Teleport>
  </div>
</template>

<script setup lang="ts">
import "@videojs/html/video/player";
import type { VideoPlayerStore } from "@videojs/html";
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, useTemplateRef, watch } from "vue";
import { useRoute } from "vue-router";
import { getPreviewURL, getPreviewURLPublic } from "@/api/resources.js";
import { resourcesApi } from "@/api/index.js";
import PreviewNotice from "@/components/files/preview/PreviewNotice.vue";
import LoadingSpinner from "@/components/ui/feedback/LoadingSpinner.vue";
import FloatingActionButton from "@/components/ui/controls/FloatingActionButton.vue";
import PlayerOverlays from "@/components/files/player/PlayerOverlays.vue";
import PlayerSettingsMenu from "@/components/files/player/PlayerSettingsMenu.vue";
import PlayerTimeSlider from "@/components/files/player/PlayerTimeSlider.vue";
import VideoSkin from "@/components/files/player/skins/video/VideoSkin.vue";
import { useCaptionSize } from "@/composables/player/useCaptionSize.ts";
import { createCaptionPreferenceSync, createPlaybackPreferenceSync } from "@/composables/player/playerPreferenceSync.ts";
import { useDoubleTapSeek } from "@/composables/player/useDoubleTapSeek.ts";
import { useEmbeddedArtwork } from "@/composables/player/useEmbeddedArtwork.ts";
import { useFullscreen } from "@/composables/preview/useFullscreen.ts";
import { useFullscreenState } from "@/composables/player/useFullscreenState.ts";
import { useGestureState } from "@/composables/player/useGestureState.ts";
import { useMediaKeyboard } from "@/composables/player/useMediaKeyboard.ts";
import {
  type PlayerEmits,
  type PlayerFile,
  stripPlaybackTimeFromUrl,
  useMediaPlayer,
} from "@/composables/player/useMediaPlayer.ts";
import { buildMediaSessionInfo, useMediaSession } from "@/composables/player/useMediaSession.ts";
import { usePlaybackQueue } from "@/composables/player/usePlaybackQueue.ts";
import { useSwipeNavigationGestures } from "@/composables/player/useSwipeNavigationGestures.ts";
import { useTranscodePlayback } from "@/composables/player/useTranscodePlayback.ts";
import { toStandardLocale, useI18n } from "@/i18n/index.ts";
import { getStoredCaptionSize, setStoredCaptionSize, type CaptionSize } from "@/composables/player/playerStorage.ts";
import { primePlay } from "@/player/playback/playbackIntent.ts";
import { errorMessage, errorName, type PlayerError } from "@/player/playerErrors.ts";
import { transcodeWarn } from "@/player/transcoding/transcodeDebug.ts";
import {
  isTranscodeHlsMode,
  isTranscodeMode,
  normalizeTranscodeMode,
  TRANSCODE_HLS_MODES,
  type TranscodeHlsMode,
} from "@/player/transcoding/transcodeMode.ts";
import { enableScrubPreview } from "@/player/ui/scrubPreview.ts";
import { enableVideoLoadingIndicator, type VideoLoadingIndicator } from "@/player/ui/videoLoading.ts";
import { getters, state } from "@/store/index.ts";
import type { FileListItem } from "@/types/files.ts";
import type { SubtitleTrack as FileSubtitleTrack } from "@/types/media.ts";
import { getSubtitleFormatExtension } from "@/player/tracks/subtitles.ts";

interface VideoFile extends PlayerFile {
  modified?: string;
  hasPreview?: boolean;
  viewToken?: string;
  subtitles?: FileSubtitleTrack[];
  metadata?: {
    title?: string;
    artist?: string;
    album?: string;
    year?: string | number;
    albumArt?: string;
    duration?: number;
    videoCodec?: string;
    audioCodec?: string;
  };
}

interface SubtitleTrack {
  src?: string;
  name?: string;
  srclang?: string;
  language?: string;
}

const props = withDefaults(
  defineProps<{
    /** Identifies the file; a new key swaps the file on the same player. */
    fileKey?: string;
    raw: string;
    req: VideoFile;
    subtitlesList?: SubtitleTrack[];
    autoPlayEnabled?: boolean;
    listing?: FileListItem[];
  }>(),
  {
    subtitlesList: () => [],
    autoPlayEnabled: false,
    listing: () => [],
  },
);

const emit = defineEmits<PlayerEmits>();

const { t, locale } = useI18n();
const fullscreenHost = useFullscreen();
const route = useRoute();
const mediaLang = computed(() => toStandardLocale(locale.value));
const captionSize = ref<CaptionSize>(getStoredCaptionSize());

// The Video.js store is held in a shallow ref: it is a third-party object and must not be deep-proxied.
const player = shallowRef<VideoPlayerStore | null>(null);
const playerElement = useTemplateRef<HTMLElement & { readonly store: VideoPlayerStore }>("playerElement");
const videoElement = useTemplateRef<HTMLVideoElement>("videoElement");
const timeSlider = useTemplateRef<InstanceType<typeof PlayerTimeSlider>>("timeSlider");

/** Centered spinner while the video is loading or buffering. */
const videoPlaybackLoading = ref(false);

let scrubPreviewCleanup: (() => void) | null = null;
let videoLoadingCleanup: VideoLoadingIndicator | null = null;

// --- Derived state ---
const hasSubtitles = computed(() => props.subtitlesList.length > 0);
const fileName = computed(() => (props.req.name ? props.req.name.replace(/\.[^/.]+$/, "") : ""));
const { metadata, albumArtUrl, loadMediaMetadata, cleanupAlbumArt } = useEmbeddedArtwork({
  getMetadata: () => props.req.metadata,
  getFileName: () => fileName.value,
});

const scrubPreviewEnabled = computed(() => Boolean(props.req?.hasPreview) && getters.previewPerms().video);
const artworkUrl = computed(() => {
  if (albumArtUrl.value) return albumArtUrl.value;
  if (!scrubPreviewEnabled.value) return undefined;
  return getters.isShare()
    ? getPreviewURLPublic(props.req.path ?? "", "original")
    : `${getPreviewURL(props.req.source, props.req.path, props.req.modified)}&size=original`;
});

const { applyCaptionSize } = useCaptionSize({ getContainer: () => getContainerElement(), getSize: () => captionSize.value });
const {
  setupMediaSession,
  updateMediaSessionMetadata,
  updateMediaSessionNavHandlers,
  updateMediaSessionPlaybackState,
  clearMediaSession,
} = useMediaSession(player);
const gestures = useGestureState();
const queue = usePlaybackQueue({
  getReq: () => props.req,
  getListing: () => props.listing,
  onQueueChange: updateMediaSessionNavHandlers,
});
const {
  queueCount,
  playbackQueue,
  loop,
  playbackMode,
  setPlaybackMode,
  setLoop,
  toastVisible,
  toastType,
  toastIcon,
  playbackModeMessage,
  showQueuePrompt,
  toggleSingleLoop,
  cyclePlaybackModes,
} = queue;

const shouldAutoplay = computed(() => props.autoPlayEnabled || playbackQueue.value.length > 1);

const {
  transcodeMode,
  transcodeEnabled,
  switchTranscodeMode,
  transcodeSwitchInProgress,
  transcodeOffer,
  transcodePlayback,
  startRequested,
  lockedNativeVideoSrc,
  transcodeActive,
  transcodeStartInProgress,
  isTranscodePlaybackMode,
  wantsTranscodePlayback,
  formatNeedsTranscode,
  shouldProactivelyOfferTranscode,
  shouldAttachVideoStream,
  nativeVideoSrc,
  videoElementAutoplay,
  videoStreamAttached,
  resetFileState,
  initTranscodeModeFromRoute,
  ensureTranscodePlaybackController,
  offerTranscodePlayback,
  startTranscodePlayback,
  teardownTranscodePlayback,
  disposeTranscodeController,
  attachVideoStreamAndPlay,
  clearAttachVideoStreamWait,
  cancelNativeAttach,
  disarmResumeOnNextGesture,
  startVideoTranscode,
  onVideoLoadedMetadata,
  onVideoPlaybackError,
} = useTranscodePlayback({
  player,
  shouldAutoplay,
  getReq: () => props.req,
  getRaw: () => props.raw,
  getRoute: () => route,
  getVideoElement: () => videoElement.value,
  getPlaybackMedia: () => getActiveMediaElement(),
  getContainerElement: () => getContainerElement(),
  isTornDown: () => lifecycle.tornDown,
  isPlaybackLoading: () => videoPlaybackLoading.value,
  onStreamAttach: () => videoLoadingCleanup?.expectPlayback?.(),
  onPlaybackStart: () => emit("playback-start"),
  onOfferShown,
});
/** The offer is on screen: stop the media and the HLS session, the instance stays for the next file or the accept. */
function onOfferShown(): void {
  releaseFile();
  videoPlaybackLoading.value = false;
}

function getTranscodeModeLabel(mode: string): string {
  switch (normalizeTranscodeMode(mode)) {
    case "datasaver":
      return t("general.dataSaver", { suffix: "" });
    case "balanced":
      return t("general.balanced", { suffix: "" });
    case "quality":
      return t("general.quality", { suffix: "" });
    default:
      return t("general.off", { suffix: "" });
  }
}

const transcodeProfileOptions = computed<TranscodeHlsMode[]>(() => {
  const live = state.mediaSettings?.profiles;
  const configured: readonly string[] = Array.isArray(live) ? live : TRANSCODE_HLS_MODES;
  return configured.filter(isTranscodeHlsMode);
});
const transcodeMenu = computed(() => {
  if (!transcodeEnabled.value || !getters.isLoggedIn() || getters.isShare()) {
    return null;
  }
  return {
    mode: transcodeMode.value,
    options: ["native", ...transcodeProfileOptions.value].map((value) => ({
      value,
      label: getTranscodeModeLabel(value),
    })),
    disabled: transcodeSwitchInProgress.value,
  };
});

function onTranscodeModeSelect(value: string): void {
  if (transcodeSwitchInProgress.value || !isTranscodeMode(value)) {
    return;
  }
  const playPrime = player.value && !player.value.paused ? primePlay(getActiveMediaElement()) : null;
  void switchTranscodeMode(value, { playPrime });
}

function onCaptionSize(size: CaptionSize): void {
  setStoredCaptionSize(size);
  captionSize.value = size;
  applyCaptionSize();
}

// --- Transcode offer (shown instead of the player when native playback is not possible) ---
/** True while the pre-mount "does this need transcoding?" check runs, so the player is not flashed first. */
const offerCheckPending = ref(false);
const canDownload = computed(() => getters.sourcePermissions().download);
const downloadUrl = computed(() => {
  if (getters.isShare()) {
    return resourcesApi.getDownloadURLPublic(
      { path: state.shareInfo.subPath, hash: state.shareInfo.hash },
      [props.req.path as string],
    );
  }
  return resourcesApi.getDownloadURL(props.req.source, props.req.path);
});
const transcodeOfferMessage = computed(() => {
  if (!transcodeOffer.value) {
    return "";
  }
  switch (transcodeOffer.value.mode) {
    case "user_limit":
      return t("player.transcodeUserLimitReached");
    case "system_limit":
      return t("player.transcodeSystemLimitReached", { limit: transcodeOffer.value.systemLimit });
    default:
      return t("player.transcodeUnsupportedFormat");
  }
});
const transcodeOfferTitle = computed(() => {
  if (!transcodeOffer.value) {
    return "";
  }
  return transcodeOffer.value.mode === "offer" ? t("player.transcodeUnsupportedFormat") : t("files.noPreview");
});
const showTranscodeOfferDetail = computed(() => transcodeOffer.value?.mode !== "offer");
const showTranscodeSessionList = computed(() => {
  const mode = transcodeOffer.value?.mode;
  if (!mode || mode === "offer") {
    return false;
  }
  return (transcodeOffer.value?.sessions?.length ?? 0) > 0;
});

const doubleTap = useDoubleTapSeek({
  player,
  gestures,
  getPreviewType: () => "video",
  getAudioGestureRoot: () => null,
  getVideoGestureRoot: () => getContainerElement(),
  requestPlay,
});
const {
  hasStartedPlayback,
  setupDoubleTapSeek,
  teardownDoubleTapSeek,
} = doubleTap;
const swipe = useSwipeNavigationGestures({
  player,
  gestures,
  getPreviewType: () => "video",
  isMobileLyricsActive: () => false,
  getGestureSurface: doubleTap.getGestureSurface,
  // Only the picture follows the finger; controls and floating buttons stay put.
  getSwipeTargets: () => [videoElement.value, getContainerElement()?.querySelector<HTMLElement>("media-poster")],
  isControlOrMenuTarget: doubleTap.isControlOrMenuTarget,
  onNavigatePrevious: () => emit("navigate-previous"),
  onNavigateNext: () => emit("navigate-next"),
  onClosePreview: () => emit("close-preview"),
});
const { speedToastVisible, speedToastMessage, setupSwipeGestures, teardownSwipeGestures, clearDismissAnimTimers } = swipe;
const { onFullscreenEnter, onFullscreenExit } = useFullscreenState({
  onEnter: swipe.resetEdgeGestureImmediate,
  getContainer: () => getContainerElement(),
});
const {
  lifecycle,
  createPlayer,
  setupSharedEvents,
  subscribeStore,
  getActiveMediaElement,
  getContainerElement,
  stopMediaElement,
  setMountedFile,
  releaseFile,
  resumeFile,
  getReleasedFile,
  reapplyPlaybackRate,
  destroyPlayer,
} = useMediaPlayer({
  kind: "video",
  player,
  getPlayerElement: () => playerElement.value,
  getMediaElement: () => videoElement.value,
  getRequestedFile: () => props.req,
  onPlaybackState: updateMediaSessionPlaybackState,
  destroy,
  beforeStopMedia: clearAttachVideoStreamWait,
  onReleaseFile: () => {
    cancelNativeAttach();
    teardownTranscodePlayback({ stopSession: true });
    disarmResumeOnNextGesture();
  },
  restoreSource: restoreFileSource,
});
const { attachKeyboard, detachKeyboard } = useMediaKeyboard({
  getPreviewType: () => "video",
  cyclePlaybackModes,
  toggleSingleLoop,
  showQueuePrompt,
  toggleDesktopPanel: () => undefined, // the desktop panel exists only in AudioPlayer
  getContainer: () => getContainerElement(),
});

/** Captions menu: show format only (e.g. `.srt`, `.ass`), not the video basename. */
function subtitleTrackLabel(sub: SubtitleTrack): string {
  const ext = getSubtitleFormatExtension(sub?.name || "");
  return ext || sub?.name || "";
}

function resetFilePlaybackState(): void {
  resetFileState();
  hasStartedPlayback.value = false;
  // HLS playback sets the container's aspect ratio from the stream; the next file starts without it.
  const container = getContainerElement();
  if (container) {
    container.style.aspectRatio = "";
  }
}

function onPageHide(event: PageTransitionEvent): void {
  if (event.persisted) return;
  teardownTranscodePlayback({ stopSession: true, keepalive: true });
  stopMediaElement();
}

/**
 * Stops playback and releases the player, listeners, transcode session and album art.
 * Only the final teardown uses it: the offer and swaps keep the player alive.
 */
function teardownPlayer(): void {
  if (lifecycle.tornDown) {
    return;
  }
  lifecycle.tornDown = true;
  cleanupAlbumArt();
  if (scrubPreviewCleanup) {
    scrubPreviewCleanup();
    scrubPreviewCleanup = null;
  }
  if (videoLoadingCleanup) {
    videoLoadingCleanup();
    videoLoadingCleanup = null;
  }
  videoPlaybackLoading.value = false;
  lifecycle.mountedFile = null;
  lockedNativeVideoSrc.value = null;
  const media = getActiveMediaElement();

  if (media) {
    stopMediaElement(media);
  }
  teardownTranscodePlayback({ stopSession: true });
  disarmResumeOnNextGesture();

  if (player.value) {
    teardownSwipeGestures();
    teardownDoubleTapSeek();
    clearMediaSession();
  }
  destroyPlayer(media);
}

/** Final teardown: also releases the transcode controller */
function destroy(): void {
  teardownPlayer();
  disposeTranscodeController({ stopSession: true });
}

/**
 * The offer's accept button. The player is still alive (the offer only stopped it), so HLS starts on it;
 * a player that was never created (the offer came before the first mount) is created now.
 */
async function onStartTranscodeClick(): Promise<void> {
  const generation = swapGeneration;
  const isCurrent = () => generation === swapGeneration && !lifecycle.unmounted;
  if (!(await startVideoTranscode(isCurrent)) || !isCurrent()) {
    return;
  }
  resetFilePlaybackState();
  if (!player.value) {
    void initializePlayer();
    return;
  }
  await startFile();
}

/** Starts playback from the gesture surface or the overlaid play button */
function requestPlay(): void {
  if (transcodeSwitchInProgress.value) return;
  if (formatNeedsTranscode.value && !isTranscodePlaybackMode.value && !transcodeActive.value) {
    void offerTranscodePlayback();
    return;
  }
  void Promise.resolve(player.value?.play()).catch((playErr: PlayerError) => {
    transcodeWarn("player.play failed", { message: errorMessage(playErr) });
    if (errorName(playErr) === "NotSupportedError" && !transcodeActive.value) {
      void offerTranscodePlayback();
    }
  });
}

function handlePlay(): void {
  if (lifecycle.tornDown) {
    return;
  }
  if (transcodeOffer.value) {
    player.value?.pause();
    return;
  }
  if (!shouldAttachVideoStream.value && !videoStreamAttached.value) {
    player.value?.pause();
    void attachVideoStreamAndPlay();
    return;
  }
  emit("playback-start");
  if (isTranscodePlaybackMode.value && !transcodeActive.value && !transcodeStartInProgress.value) {
    void startTranscodePlayback({ autoplay: true });
  }
}

async function initializePlayer(): Promise<void> {
  if (!videoElement.value || player.value || lifecycle.tornDown) {
    return;
  }
  await nextTick();
  if (!videoElement.value || player.value || lifecycle.tornDown) {
    return;
  }
  void mountPlayer();
}

/** True while a mount that is in progress still has a media element and no player. */
function canContinueMount(): boolean {
  return Boolean(videoElement.value) && !lifecycle.tornDown && !player.value;
}

/** Bumped by every file swap; async work started for an older file compares it and stops. */
let swapGeneration = 0;
let captionPreference: ReturnType<typeof createCaptionPreferenceSync> | null = null;

async function mountPlayer(): Promise<void> {
  if (!canContinueMount() || lifecycle.mountInProgress) {
    return;
  }
  lifecycle.mountInProgress = true;
  const generation = swapGeneration;
  try {
    ensureTranscodePlaybackController();
    if (!(await prepareFile(() => generation === swapGeneration && canContinueMount()))) {
      return;
    }
    await setupPlayerInstance();
    if (!player.value) {
      return;
    }
    await startFile();
  } finally {
    lifecycle.mountInProgress = false;
    if (generation !== swapGeneration) {
      // another file arrived while this mount was running for the previous one
      void initializePlayer();
    }
  }
}

/**
 * Per file, before the new source is attached: the transcode mode from the route and the proactive offer.
 * Returns false when the caller must stop (`isCurrent` turned false, or the offer is showing for this file).
 */
async function prepareFile(isCurrent: () => boolean): Promise<boolean> {
  setMountedFile(props.req?.source, props.req?.path);
  initTranscodeModeFromRoute();
  await stripPlaybackTimeFromUrl();
  if (!isCurrent()) {
    return false;
  }
  if (!startRequested.value && !wantsTranscodePlayback.value && shouldProactivelyOfferTranscode.value) {
    await offerTranscodePlayback();
    if (!isCurrent() || transcodeOffer.value) {
      return false;
    }
  }
  return true;
}

/** Per instance, once: the player, media session handlers, events and gestures. */
async function setupPlayerInstance(): Promise<void> {
  await createPlayer();
  if (!player.value) {
    return;
  }
  setupMediaSession(mediaSessionInfo());
  setupPlayerEvents();
}

function shouldStartTranscodeWithFile(): boolean {
  return startRequested.value || (wantsTranscodePlayback.value && !shouldProactivelyOfferTranscode.value);
}

async function restoreFileSource(): Promise<void> {
  if (lifecycle.tornDown || lifecycle.unmounted || transcodeOffer.value || !player.value) {
    return;
  }
  const generation = swapGeneration;
  const releasedAtStart = getReleasedFile();
  resetFilePlaybackState();
  await nextTick();
  if (
    generation !== swapGeneration ||
    getReleasedFile() !== releasedAtStart ||
    lifecycle.unmounted ||
    transcodeOffer.value
  ) {
    return;
  }
  const media = videoElement.value;
  const src = nativeVideoSrc.value;
  if (media && src && media.getAttribute("src") !== src) {
    media.setAttribute("src", src);
    media.load();
  }
  reapplyPlaybackRate();
  await startFile();
}

/** Per file once the player exists: scrub preview, loading indicator and the transcode start. */
async function startFile(): Promise<void> {
  resumeFile();
  setupScrubPreview();
  setupVideoLoadingIndicator();
  if (shouldStartTranscodeWithFile()) {
    await startTranscodePlayback({
      autoplay: startRequested.value || shouldAutoplay.value,
    });
  }
}

/**
 * A new file on the same player (pre-flush: the per-file state is reset before the template computes the new `:src`).
 * Without a player (the first file's offer was showing, a destroy, or an early failure) it creates one for the new file.
 */
async function onFileSwap(newKey?: string, oldKey?: string): Promise<void> {
  if (!newKey || newKey === oldKey || lifecycle.unmounted) {
    return;
  }
  const generation = ++swapGeneration;
  captionPreference?.expectNewTracks();
  doubleTap.cancelPendingEdgeClick();
  const heldRate = swipe.resetEdgeGestureImmediate();
  offerCheckPending.value = false;
  const isCurrent = () =>
    generation === swapGeneration && !lifecycle.unmounted && !lifecycle.tornDown && Boolean(player.value);
  releaseFile(heldRate);
  resetFilePlaybackState();
  startRequested.value = false;
  transcodeOffer.value = null;
  videoPlaybackLoading.value = false;
  lifecycle.tornDown = false;
  loadMediaMetadata();
  if (!player.value) {
    await nextTick();
    if (generation === swapGeneration) {
      void initializePlayer();
    }
    return;
  }
  updateMediaSessionMetadata(mediaSessionInfo());
  if (!(await prepareFile(isCurrent))) {
    return;
  }
  await nextTick(); // the template sets the new src
  if (!isCurrent()) {
    return;
  }
  reapplyPlaybackRate();
  await startFile();
}

watch(() => props.fileKey, onFileSwap, { flush: "pre" });

const mediaSessionInfo = () => buildMediaSessionInfo(metadata.value, fileName.value, artworkUrl.value);

function getPlaybackDuration(): number {
  const fromPlayer = player.value?.duration;
  if (fromPlayer && Number.isFinite(fromPlayer) && fromPlayer > 0) {
    return fromPlayer;
  }
  const meta = props.req?.metadata?.duration;
  if (meta && Number.isFinite(meta) && meta > 0) {
    return meta;
  }
  return 0;
}

function setupScrubPreview(): void {
  scrubPreviewCleanup?.();
  scrubPreviewCleanup = null;
  const media = getActiveMediaElement();
  if (!scrubPreviewEnabled.value || !media) {
    return;
  }
  scrubPreviewCleanup = enableScrubPreview({
    container: getContainerElement(),
    media,
    slider: timeSlider.value?.getElement(),
    isFullscreen: () => player.value?.isFullscreen ?? false,
    buildPreviewUrl: (atPercentage: number) => {
      const base = getters.isShare()
        ? getPreviewURLPublic(props.req.path ?? "", "large")
        : `${getPreviewURL(props.req.source, props.req.path, props.req.modified)}&size=large`;
      return `${base}&atPercentage=${atPercentage}`;
    },
    getDuration: () => getPlaybackDuration(),
  });
}

function setupVideoLoadingIndicator(): void {
  const media = getActiveMediaElement();
  if (!media) {
    return;
  }
  videoLoadingCleanup?.();
  videoLoadingCleanup = enableVideoLoadingIndicator(media, (loading: boolean) => {
    videoPlaybackLoading.value = loading;
  });
}

function setupPlayerEvents(): void {
  if (!player.value) return;
  const syncTranscode = (paused: boolean) =>
    transcodePlayback.value?.updatePlayback({ currentTime: player.value?.currentTime, paused });
  setupSharedEvents({
    play: () => {
      hasStartedPlayback.value = true;
      syncTranscode(false);
    },
    pause: () => {
      syncTranscode(true);
    },
    timeupdate: () => {
      if (transcodePlayback.value?.sessionController) {
        syncTranscode(player.value?.paused ?? true);
      }
    },
  });
  let wasFullscreen = false;
  subscribeStore(() => {
    const fullscreen = player.value?.isFullscreen ?? false;
    if (fullscreen === wasFullscreen) return;
    wasFullscreen = fullscreen;
    if (fullscreen) void onFullscreenEnter();
    else onFullscreenExit();
  });
  applyCaptionSize();
  const syncPlaybackPreferences = createPlaybackPreferenceSync(player.value, getActiveMediaElement);
  syncPlaybackPreferences();
  subscribeStore(syncPlaybackPreferences);
  captionPreference = createCaptionPreferenceSync(player.value);
  captionPreference.sync();
  subscribeStore(captionPreference.sync);
  setupDoubleTapSeek();
  setupSwipeGestures();
}

onMounted(async () => {
  // Record the mounted file before any async prepare step so route-leave
  // detection works while the player is still waiting on subtitles/metadata.
  setMountedFile(props.req?.source, props.req?.path);
  loadMediaMetadata();
  let offerLookupStale = false;
  if (shouldProactivelyOfferTranscode.value) {
    // Decide before the player appears: an unsupported format gets the offer, not a blank player.
    const generation = swapGeneration;
    offerCheckPending.value = true;
    try {
      await offerTranscodePlayback();
    } finally {
      if (generation === swapGeneration) {
        offerCheckPending.value = false;
      }
    }
    offerLookupStale = generation !== swapGeneration;
  }
  if (!offerLookupStale && !transcodeOffer.value) {
    void initializePlayer();
  }
  if (lifecycle.unmounted) return;
  attachKeyboard();
  window.addEventListener("pagehide", onPageHide);
});

onBeforeUnmount(() => {
  lifecycle.unmounted = true;
  clearDismissAnimTimers();
  disarmResumeOnNextGesture();
  try {
    destroy();
  } finally {
    clearMediaSession();
    detachKeyboard();
    window.removeEventListener("pagehide", onPageHide);
  }
});

defineExpose({ destroy });
</script>

<style scoped>
.video-player-element {
  display: block;
  width: 100%;
  height: 100%;
}

.video-player-container {
  position: relative;
  width: 100%;
  height: 100%;
  background-color: #000;
}

.video-loading-overlay {
  position: absolute;
  inset: 0;
  z-index: 6;
  display: flex;
  align-items: center;
  justify-content: center;
  pointer-events: none;
  background: rgb(0 0 0 / 35%);
}

.transcode-offer-message {
  margin: 1rem 0;
  text-align: center;
}

.transcode-session-list {
  list-style: none;
  padding: 0;
  margin: 0 0 1rem;
  text-align: center;
}

.transcode-session-list li {
  margin: 0.25rem 0;
}

.transcode-session-source {
  opacity: 0.7;
}
</style>

<style>
.vjs-skin-host video::cue {
  color: #fff;
  background-color: transparent;
  font-size: var(--fb-captions-font-size, max(24px, 4vmin));
  font-weight: 700;
  line-height: 150%;
  text-shadow:
    0.0625em 0.0625em 0 #000,
    -0.0625em 0.0625em 0 #000,
    -0.0625em -0.0625em 0 #000,
    0.0625em -0.0625em 0 #000,
    0 0.08em 0.2em rgb(0 0 0 / 55%);
}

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

.video-player-container .vjs-skin-host {
  height: 100%;
}
</style>
