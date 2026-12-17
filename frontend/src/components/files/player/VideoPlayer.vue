<template>
  <div class="media-player">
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
      <!-- @vue-ignore -->
      <video-player
        ref="playerElement"
        class="video-player-element"
        :content-title="contentTitle"
      >
        <VideoSkin :artist="artist" :artwork="artworkUrl">
          <template #indicators>
            <PlayerToast :toast="playerToast" />
          </template>
          <template #time-slider>
            <PlayerTimeSlider ref="timeSlider" :store="player" variant="video" :time-label="!scrubPreviewEnabled" />
          </template>
          <template #speed>
            <button
              type="button"
              id="video-speed-trigger"
              class="media-button video-queue-button"
              aria-keyshortcuts="S"
              :aria-label="t('player.playbackSpeed.title')"
              @click="showPlaybackSpeedPrompt"
            >
              <media-icon family="neutral" name="speed" class="media-button-icon"></media-icon>
              <span v-if="speedChanged" class="video-speed-label">{{ speedLabel }}</span>
            </button>
            <media-tooltip trigger="video-speed-trigger" side="bottom" class="media-popup media-popup-safe-area media-popup-transition media-popup-surface media-tooltip">
              <media-tooltip-label>{{ t('player.playbackSpeed.title') }}</media-tooltip-label>
              <!-- i18n-ignore -->
              <media-tooltip-shortcut class="media-tooltip-shortcut">S</media-tooltip-shortcut>
            </media-tooltip>
          </template>
          <template #queue>
            <button
              type="button"
              id="video-queue-trigger"
              class="media-button video-queue-button"
              aria-keyshortcuts="Q"
              :aria-label="t('player.QueueButtonHint')"
              @click="showQueuePrompt"
            >
              <i class="material-symbols">queue_music</i>
              <span v-if="queueCount > 1" class="video-queue-badge">{{ queueCount }}</span>
            </button>
            <media-tooltip trigger="video-queue-trigger" side="bottom" class="media-popup media-popup-safe-area media-popup-transition media-popup-surface media-tooltip">
              <media-tooltip-label>{{ t('player.QueueButtonHint') }}</media-tooltip-label>
              <!-- i18n-ignore -->
              <media-tooltip-shortcut class="media-tooltip-shortcut">Q</media-tooltip-shortcut>
            </media-tooltip>
          </template>
          <template #settings>
            <PlayerSettingsMenu
              :show-captions="hasSubtitles"
              :caption-size="captionSize"
              :playback-mode="playbackMode"
              :loop="loop"
              :transcode="transcodeMenu"
              @captions="onCaptions"
              @caption-size="onCaptionSize"
              @open-speed="showPlaybackSpeedPrompt"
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
            <track kind="captions" v-for="sub in subtitlesList" :key="sub.name"
              :src="subtitlePlayback?.urls[sub.name]" :data-subtitle-name="sub.name"
              :label="subtitleTrackLabel(sub)" :srclang="sub.srclang || sub.language"
              :data-badge="getSubtitleLanguageBadge(sub.language, sub.srclang)" />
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
          <CaptionsOverlay :media="videoElement" />
        </VideoSkin>
      </video-player>
      </media-i18n>
    </div>
    <ScrubPreview
      ref="scrubPreview"
      :get-media="getActiveMediaElement"
      :get-slider="() => timeSlider?.getElement()"
      :get-container="getContainerElement"
      :build-preview-url="buildScrubPreviewUrl"
      :get-duration="getPlaybackDuration"
    />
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
import CaptionsOverlay from "@/components/files/player/controls/CaptionsOverlay.vue";
import PlayerToast from "@/components/files/player/controls/PlayerToast.vue";
import PlayerSettingsMenu from "@/components/files/player/controls/PlayerSettingsMenu.vue";
import PlayerTimeSlider from "@/components/files/player/controls/PlayerTimeSlider.vue";
import ScrubPreview from "@/components/files/player/controls/ScrubPreview.vue";
import VideoSkin from "@/components/files/player/skins/VideoSkin.vue";
import { removeExtension } from "@/utils/files/files.js";
import { usePlayerToast } from "@/composables/player/usePlayerToast.ts";
import { getCaptionSizeLabel, useCaptionSize } from "@/composables/player/useCaptionSize.ts";
import { createCaptionPreferenceSync, createPlaybackPreferenceSync } from "@/composables/player/playerPreferenceSync.ts";
import { closeMediaAudioGraph } from "@/player/audio/mediaAudioGraph.ts";
import { bindPlaybackSpeed, playbackSpeed, showPlaybackSpeedPrompt } from "@/composables/player/usePlaybackSpeed.ts";
import { isControlOrMenuTarget, useNavChromePeek } from "@/composables/player/useNavChromePeek.ts";
import { useEmbeddedArtwork } from "@/composables/player/useEmbeddedArtwork.ts";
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
import { formatArtist } from "@/player/playback/playbackQueue.ts";
import { SubtitlePlayback } from "@/player/playback/subtitlePlayback.ts";
import {
  isTranscodeHlsMode,
  isTranscodeMode,
  normalizeTranscodeMode,
  TRANSCODE_HLS_MODES,
  type TranscodeHlsMode,
} from "@/player/transcoding/transcodeMode.ts";
import { enableVideoLoadingIndicator, type VideoLoadingIndicator } from "@/player/ui/videoLoading.ts";
import { getters, state } from "@/store/index.ts";
import type { FileListItem } from "@/types/files.ts";
import type { SubtitleTrack as FileSubtitleTrack } from "@/types/media.ts";
import { getSubtitleFormatExtension, getSubtitleLanguageBadge } from "@/player/tracks/subtitles.ts";

interface VideoFile extends PlayerFile {
  source: string;
  path: string;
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

const props = withDefaults(
  defineProps<{
    /** Identifies the file then a new key swaps the file on the same player. */
    fileKey?: string;
    raw: string;
    req: VideoFile;
    autoPlayEnabled?: boolean;
    listing?: FileListItem[];
  }>(),
  {
    autoPlayEnabled: false,
    listing: () => [],
  },
);

const emit = defineEmits<PlayerEmits>();

const { t, locale } = useI18n();
const route = useRoute();
const mediaLang = computed(() => toStandardLocale(locale.value));
const captionSize = ref<CaptionSize>(getStoredCaptionSize());

// The Video.js store is held in a shallow ref: it is a third-party object and must not be deep-proxied.
const player = shallowRef<VideoPlayerStore | null>(null);
const playerElement = useTemplateRef<HTMLElement & { readonly store: VideoPlayerStore }>("playerElement");
const videoElement = useTemplateRef<HTMLVideoElement>("videoElement");
const timeSlider = useTemplateRef<InstanceType<typeof PlayerTimeSlider>>("timeSlider");
const scrubPreview = useTemplateRef<InstanceType<typeof ScrubPreview>>("scrubPreview");

/** Centered spinner while the video is loading or buffering. */
const videoPlaybackLoading = ref(false);

let videoLoadingCleanup: VideoLoadingIndicator | null = null;

// --- Derived state ---
const subtitlesList = computed(() => props.req.subtitles ?? []);
const subtitlePlayback = ref<SubtitlePlayback | null>(null);
const hasSubtitles = computed(() => subtitlesList.value.length > 0);
const speedLabel = computed(() => t("player.playbackSpeed.speedValue", { value: String(Number(playbackSpeed.speed.toFixed(2))) }));
const speedChanged = computed(() => Number(playbackSpeed.speed.toFixed(2)) !== 1);
const fileName = computed(() => (props.req.name ? props.req.name.replace(/\.[^/.]+$/, "") : ""));
const { metadata, albumArtUrl, loadMediaMetadata, cleanupAlbumArt } = useEmbeddedArtwork({
  getMetadata: () => props.req.metadata,
  getFileName: () => fileName.value,
});

const contentTitle = computed(() => metadata.value?.title || removeExtension(props.req.name));

const artist = computed(() => formatArtist(metadata.value?.artist));

const scrubPreviewEnabled = computed(() => Boolean(props.req?.hasPreview) && getters.previewPerms().video);

const thumbnailEnabled = computed(() => {
  if (!scrubPreviewEnabled.value || state.shareInfo?.disableThumbnails) return false;
  const name = props.req.name ?? "";
  const dot = name.lastIndexOf(".");
  const disabled = state.user?.disablePreviewExt?.toLowerCase().split(/[\s,]+/) ?? [];
  return dot <= 0 || !disabled.includes(name.slice(dot).toLowerCase());
});

const artworkUrl = computed(() => {
  if (albumArtUrl.value) return albumArtUrl.value;
  if (!thumbnailEnabled.value) return undefined;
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
  toastCount,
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
  if (value !== transcodeMode.value) showPlayerToast({ icon: "hd", message: getTranscodeModeLabel(value) });
  const playPrime = player.value && !player.value.paused ? primePlay(getActiveMediaElement()) : null;
  void switchTranscodeMode(value, { playPrime });
}

function onCaptionSize(size: CaptionSize): void {
  setStoredCaptionSize(size);
  captionSize.value = size;
  applyCaptionSize();
  showPlayerToast({ icon: "closed_caption", message: getCaptionSizeLabel(size, t) });
}

function onCaptions(value: string): void {
  const track = player.value?.textTrackList.find((item) => item.id === value);
  showPlayerToast(
    track
      ? { icon: "closed_caption", message: track.label || track.language }
      : { icon: "closed_caption_disabled", message: t("general.off", { suffix: "" }) },
  );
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

const { setupNavChromePeek, teardownNavChromePeek } = useNavChromePeek({ getSurface: () => getContainerElement() });
const swipe = useSwipeNavigationGestures({
  player,
  gestures,
  getPreviewType: () => "video",
  isMobileLyricsActive: () => false,
  getGestureSurface: () => getContainerElement(),
  getSwipeTargets: () => [videoElement.value, getContainerElement()?.querySelector<HTMLElement>("media-poster")],
  isControlOrMenuTarget,
  onNavigatePrevious: () => emit("navigate-previous"),
  onNavigateNext: () => emit("navigate-next"),
  onClosePreview: () => emit("close-preview"),
});
const { speedToastVisible, speedToastMessage, setupSwipeGestures, teardownSwipeGestures, clearDismissAnimTimers } = swipe;
const { playerToast, showPlayerToast } = usePlayerToast({ toastVisible, toastCount, toastType, toastIcon, playbackModeMessage, loop, speedToastVisible, speedToastMessage });
const { onFullscreenEnter, onFullscreenExit } = useFullscreenState({
  onEnter: swipe.resetEdgeGestureImmediate,
  getContainer: () => getContainerElement(),
});
const {
  lifecycle,
  createPlayer,
  onPlayerEvent,
  setupSharedEvents,
  subscribeStore,
  setupVolumeSliderFeedback,
  getActiveMediaElement,
  getContainerElement,
  stopMediaElement,
  setMountedFile,
  releaseFile,
  resumeFile,
  getReleasedFile,
  routeShowsMountedFile,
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

function subtitleFormatLabel(sub: FileSubtitleTrack): string {
  return getSubtitleFormatExtension(sub.name) || sub.name;
}

/** Show formats in the captions menu (e.g `.srt`, `.ass`) instead of the video name */
function subtitleTrackLabel(sub: FileSubtitleTrack): string {
  const label = subtitleFormatLabel(sub);
  const badge = getSubtitleLanguageBadge(sub.language, sub.srclang);
  const ambiguous = subtitlesList.value.some(
    (other) =>
      other.name !== sub.name &&
      subtitleFormatLabel(other) === label &&
      getSubtitleLanguageBadge(other.language, other.srclang) === badge,
  );
  if (!ambiguous) return label;
  return sub.name.startsWith(`${fileName.value}.`) ? sub.name.slice(fileName.value.length) : sub.name;
}

function disposeSubtitles(): void {
  subtitlePlayback.value?.dispose();
  subtitlePlayback.value = null;
}

function resetFilePlaybackState(): void {
  resetFileState();
  disposeSubtitles();
  // HLS playback sets the container aspect ratio from the stream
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

/** Stops playback and releases the player, listeners, transcode session and album art */
function teardownPlayer(): void {
  if (lifecycle.tornDown) {
    return;
  }
  lifecycle.tornDown = true;
  disposeSubtitles();
  cleanupAlbumArt();
  scrubPreview.value?.stop();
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
    teardownNavChromePeek();
    clearMediaSession();
  }
  destroyPlayer(media);
}

function destroy(): void {
  teardownPlayer();
  disposeTranscodeController({ stopSession: true });
}

/** The offer's accept button. The player is still alive, so HLS starts on it */
async function onStartTranscodeClick(): Promise<void> {
  const generation = swapGeneration;
  const isCurrent = () => generation === swapGeneration && !lifecycle.unmounted && routeShowsMountedFile();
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

/** Bumped by every src swap async work started for an older file compares it and stops */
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
    if (generation !== swapGeneration) {
      const current = swapGeneration;
      const isCurrent = () => current === swapGeneration && !lifecycle.unmounted && !lifecycle.tornDown;
      if (!(await prepareFile(isCurrent))) {
        return;
      }
      await nextTick(); // the template sets the new src
      if (!isCurrent()) {
        return;
      }
      reapplyPlaybackRate();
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

/** Before the new source is attached: the transcode mode from the route and the proactive offer */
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

/** the player, media session handlers, events and gestures. */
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

async function onFileSwap(newKey?: string, oldKey?: string): Promise<void> {
  if (!newKey || newKey === oldKey || lifecycle.unmounted) {
    return;
  }
  const generation = ++swapGeneration;
  captionPreference?.expectNewTracks();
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
// Replaced <track> elements (new blob URLs) must restore the saved caption language instead of saving "off".
watch(
  () => subtitlesList.value.map((sub) => sub.name).join("\n"),
  () => captionPreference?.expectNewTracks(),
  { flush: "pre" },
);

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

function buildScrubPreviewUrl(atPercentage: number): string {
  const base = getters.isShare()
    ? getPreviewURLPublic(props.req.path ?? "", "large")
    : `${getPreviewURL(props.req.source, props.req.path, props.req.modified)}&size=large`;
  return `${base}&atPercentage=${atPercentage}`;
}

function setupScrubPreview(): void {
  scrubPreview.value?.stop();
  if (scrubPreviewEnabled.value) {
    scrubPreview.value?.start();
  }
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

function syncSubtitles({ seek = false } = {}): void {
  const video = videoElement.value;
  if (!video || lifecycle.tornDown || !subtitlesList.value.length) return;
  if (!subtitlePlayback.value) {
    subtitlePlayback.value = new SubtitlePlayback(props.req.source, props.req.path);
  }
  const element = [...video.querySelectorAll("track")].find((item) => item.track?.mode === "showing");
  subtitlePlayback.value.update({
    subtitle: subtitlesList.value.find((item) => item.name === element?.dataset.subtitleName),
    track: element?.track,
    awaitingPlayback:
      transcodeSwitchInProgress.value ||
      (wantsTranscodePlayback.value && !transcodePlayback.value?.sessionController?.session?.id),
    time: video.currentTime,
    duration: video.duration,
    seek,
  });
}

let unbindPlaybackSpeed: (() => void) | undefined;

function setupPlayerEvents(): void {
  if (!player.value) return;
  const syncTranscode = (paused: boolean) =>
    transcodePlayback.value?.updatePlayback({ currentTime: player.value?.currentTime, paused });
  setupSharedEvents({
    play: () => {
      syncTranscode(false);
    },
    pause: () => {
      syncTranscode(true);
    },
    timeupdate: () => {
      syncSubtitles();
      if (transcodePlayback.value?.sessionController) {
        syncTranscode(player.value?.paused ?? true);
      }
    },
  });
  onPlayerEvent("seeked", () => syncSubtitles({ seek: true }));
  onPlayerEvent("loadedmetadata", () => syncSubtitles());
  subscribeStore(() => syncSubtitles());
  let wasFullscreen = false;
  subscribeStore(() => {
    const fullscreen = player.value?.isFullscreen ?? false;
    if (fullscreen === wasFullscreen) return;
    wasFullscreen = fullscreen;
    if (fullscreen) void onFullscreenEnter();
    else onFullscreenExit();
  });
  applyCaptionSize();
  const syncPlaybackPreferences = createPlaybackPreferenceSync(
    player.value,
    getActiveMediaElement,
    () => gestures.longPressTriggered.value,
  );
  syncPlaybackPreferences();
  subscribeStore(syncPlaybackPreferences);
  unbindPlaybackSpeed?.();
  const speedBinding = bindPlaybackSpeed(
    player.value,
    getActiveMediaElement,
    () => gestures.longPressTriggered.value,
    (rate) => showPlayerToast({ icon: "speed", message: `${rate}x` }),
  );
  unbindPlaybackSpeed = speedBinding.unbind;
  speedBinding.sync();
  subscribeStore(speedBinding.sync);
  captionPreference = createCaptionPreferenceSync(player.value);
  captionPreference.sync();
  subscribeStore(captionPreference.sync);
  setupVolumeSliderFeedback();
  setupNavChromePeek();
  setupSwipeGestures();
}

onMounted(async () => {
  setMountedFile(props.req?.source, props.req?.path);
  loadMediaMetadata();
  let offerLookupStale = false;
  if (shouldProactivelyOfferTranscode.value) {
    // Decide before the player appears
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
  const mountedMedia = getActiveMediaElement();
  try {
    destroy();
  } finally {
    unbindPlaybackSpeed?.();
    closeMediaAudioGraph(mountedMedia);
    clearMediaSession();
    detachKeyboard();
    window.removeEventListener("pagehide", onPageHide);
  }
});

defineExpose({ destroy });
</script>

<style scoped>
.video-queue-button {
  position: relative;
  width: var(--media-control-size);
  height: var(--media-control-size);
  place-items: center;
  border: 0;
  border-radius: var(--media-control-radius);
  color: var(--media-controls-foreground);
  cursor: pointer;
}

.video-queue-button .material-symbols {
  font-size: calc(var(--media-spacing) * 6);
  filter: drop-shadow(0 1px 0 var(--media-shadow-current-color));
}

.video-speed-label {
  position: absolute;
  bottom: 1px;
  left: 0;
  right: 0;
  font-size: 0.55rem;
  font-weight: 700;
  line-height: 1;
  text-align: center;
  color: #fff;
  text-shadow: 0 0 3px rgb(0 0 0 / 90%), 0 0 6px rgb(0 0 0 / 60%);
  pointer-events: none;
}

.video-queue-badge {
  position: absolute;
  top: -2px;
  right: -3px;
  min-width: 1.1em;
  font-size: 0.7rem;
  font-weight: 700;
  line-height: 1.1em;
  text-align: center;
  color: #fff;
  text-shadow: 0 0 3px rgb(0 0 0 / 90%), 0 0 6px rgb(0 0 0 / 60%);
  pointer-events: none;
}

.video-player-element {
  display: block;
  width: 100%;
  height: 100%;
}

.video-player-container {
  -webkit-touch-callout: none;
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
