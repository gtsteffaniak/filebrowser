/** Whether this server can serve transcoded playback right now. */

import { state } from '@/store/index.ts';
import { globalVars } from '@/utils/constants.ts';

/**
 * `ffmpegAvailable` is a static page constant that mirrors ffmpeg availability, which
 * cannot change without a restart. Transcoding is ffmpeg-only, so it gates the feature
 * outright. The transcode toggle is read only from the live media settings, so an admin
 * change applies without a page reload. Before those settings load (or for anonymous
 * users and shares, which never load them) transcoding reports unavailable.
 */
export function isTranscodeAvailable() {
  if (globalVars?.ffmpegAvailable !== true) {
    return false;
  }
  return state?.mediaSettings?.enabled === true;
}

/** Supported transcode playback modes in the player UI. */
export const TRANSCODE_MODES = ['native', 'quality', 'balanced', 'datasaver'];

/** Modes that use server-side HLS transcoding. */
export const TRANSCODE_HLS_MODES = ['quality', 'balanced', 'datasaver'];

export function normalizeTranscodeMode(mode) {
  const value = String(mode || 'native').toLowerCase();
  return TRANSCODE_MODES.includes(value) ? value : 'native';
}

export function isTranscodeHlsMode(mode) {
  return TRANSCODE_HLS_MODES.includes(normalizeTranscodeMode(mode));
}

/** Treat same-file active sessions as capacity-neutral for the current viewer. */
export function normalizeTranscodeSessionStatus(status, { source, path } = {}) {
  if (!status || status.canStart || status.blockReason !== 'user_limit') {
    return status;
  }
  const sameFileActive = (status.sessions || []).some(
    (session) => session.source === source && session.path === path,
  );
  if (!sameFileActive) {
    return status;
  }
  return { ...status, canStart: true, blockReason: '' };
}

/** Automatically select HLS once per preview when the server has capacity. */
export function shouldAutoStartTranscode(status, { attempted = false, alreadyActive = false } = {}) {
  return !attempted && !alreadyActive && status?.enabled !== false && status?.canStart === true;
}

/** Deliver availability only while the native offer still belongs to the current playback. */
export async function deliverNativeTranscodeStatus(fetchStatus, { isCurrent, onStatus, onError }) {
  let status;
  try {
    status = await fetchStatus();
  } catch (err) {
    if (isCurrent()) onError(err);
    return;
  }
  if (isCurrent()) onStatus(status);
}

/** Snapshot native playback, or retain the requested seek for a failed HLS startup. */
export function transcodeOfferStartSec(viewer, { hlsStartSec } = {}) {
  if (hlsStartSec !== undefined) {
    return Number.isFinite(hlsStartSec) && hlsStartSec >= 0 ? hlsStartSec : null;
  }
  if (!viewer) return null;
  const time = viewer.player?.currentTime ?? viewer.mediaElement?.currentTime;
  return Number.isFinite(time) && time > 0 ? time : 0;
}

/** Zero dimensions only imply a missing picture when a video stream is known. */
export function hasMissingNativeVideoDimensions(video, { videoCodec } = {}) {
  const codec = typeof videoCodec === 'string' ? videoCodec.trim().toLowerCase() : '';
  if (!codec || codec === 'none' || codec === 'unknown' || codec === 'n/a') return false;
  return Boolean(video && video.videoWidth === 0 && video.videoHeight === 0
    && Number.isFinite(video.duration) && video.duration > 0);
}

/** An explicit HLS URL takes precedence over native codec detection. */
export function resolveInitialTranscodeMode({ enabled, startTranscode = false, requestedMode, preferredMode } = {}) {
  if (!enabled) return 'native';
  if (isTranscodeHlsMode(requestedMode)) return normalizeTranscodeMode(requestedMode);
  if (startTranscode && isTranscodeHlsMode(preferredMode)) return normalizeTranscodeMode(preferredMode);
  return 'native';
}

/** A URL is a request, not proof of active HLS playback. Only proactive checks defer to it. */
export function canDeliverNativeTranscodeOffer({
  activationPending = false, switching = false, hlsMode = false, proactive = false, requestedMode,
} = {}) {
  return !activationPending && !switching && !hlsMode
    && !(proactive && isTranscodeHlsMode(requestedMode));
}
