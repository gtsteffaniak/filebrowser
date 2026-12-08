import { describe, expect, it, vi } from 'vitest';
import {
  TRANSCODE_HLS_MODES,
  TRANSCODE_MODES,
  isTranscodeHlsMode,
  normalizeTranscodeMode,
  normalizeTranscodeSessionStatus,
  shouldAutoStartTranscode,
  deliverNativeTranscodeStatus,
  transcodeOfferStartSec,
  hasMissingNativeVideoDimensions,
  resolveInitialTranscodeMode,
  canDeliverNativeTranscodeOffer,
} from '@/plyr/transcodeMode.js';

describe('transcodeMode', () => {
  it('normalizes supported modes', () => {
    expect(normalizeTranscodeMode('quality')).toBe('quality');
    expect(normalizeTranscodeMode('balanced')).toBe('balanced');
    expect(normalizeTranscodeMode('unknown')).toBe('native');
  });

  it('identifies HLS modes', () => {
    expect(TRANSCODE_MODES).toEqual(['native', 'quality', 'balanced', 'datasaver']);
    expect(TRANSCODE_HLS_MODES).toEqual(['quality', 'balanced', 'datasaver']);
    expect(isTranscodeHlsMode('quality')).toBe(true);
    expect(isTranscodeHlsMode('balanced')).toBe(true);
    expect(isTranscodeHlsMode('native')).toBe(false);
  });

  it('treats same-file active sessions as capacity-neutral', () => {
    const status = {
      canStart: false,
      blockReason: 'user_limit',
      sessions: [{ source: 's', path: '/clip.mp4' }],
    };
    const normalized = normalizeTranscodeSessionStatus(status, {
      source: 's',
      path: '/clip.mp4',
    });
    expect(normalized.canStart).toBe(true);
    expect(normalized.blockReason).toBe('');
  });
});

describe('automatic transcode fallback', () => {
  it('starts HLS when available', () => {
    expect(shouldAutoStartTranscode({ enabled: true, canStart: true })).toBe(true);
  });
  it('does not retry after an automatic attempt or an active HLS session', () => {
    const status = { enabled: true, canStart: true };
    expect(shouldAutoStartTranscode(status, { attempted: true })).toBe(false);
    expect(shouldAutoStartTranscode(status, { alreadyActive: true })).toBe(false);
  });
  it('respects disabled transcoding and capacity limits', () => {
    expect(shouldAutoStartTranscode({ enabled: false, canStart: true })).toBe(false);
    expect(shouldAutoStartTranscode({ enabled: true, canStart: false, blockReason: 'global_limit' })).toBe(false);
    expect(shouldAutoStartTranscode({ enabled: true, canStart: false, blockReason: 'user_limit' })).toBe(false);
    expect(shouldAutoStartTranscode(null)).toBe(false);
  });
});

describe('native fallback status delivery', () => {
  function deferred() {
    let resolve, reject;
    const promise = new Promise((ok, fail) => { resolve = ok; reject = fail; });
    return { promise, resolve, reject };
  }

  for (const reason of ['HLS activated', 'preview changed', 'manual switch pending', 'viewer closed']) {
    it.each([false, true])('suppresses late response (%s rejection) after ' + reason, async (reject) => {
      const pending = deferred();
      let current = true;
      const onStatus = vi.fn();
      const onError = vi.fn();
      const task = deliverNativeTranscodeStatus(() => pending.promise, {
        isCurrent: () => current, onStatus, onError,
      });
      current = false;
      if (reject) pending.reject(new Error('late request failure'));
      else pending.resolve({ enabled: true, canStart: true });
      await task;
      expect(onStatus).not.toHaveBeenCalled();
      expect(onError).not.toHaveBeenCalled();
    });
  }

  it('delivers current capacity failures and current request errors', async () => {
    const status = { enabled: true, canStart: false, blockReason: 'global_limit' };
    const error = new Error('request failed');
    const onStatus = vi.fn();
    const onError = vi.fn();
    const callbacks = { isCurrent: () => true, onStatus, onError };
    await deliverNativeTranscodeStatus(async () => status, callbacks);
    await deliverNativeTranscodeStatus(async () => { throw error; }, callbacks);
    expect(onStatus).toHaveBeenCalledExactlyOnceWith(status);
    expect(onError).toHaveBeenCalledExactlyOnceWith(error);
  });
});

describe('native fallback playhead', () => {
  it('preserves the position before the viewer is replaced', () => {
    const viewer = { player: { currentTime: 120.5 }, mediaElement: { currentTime: 120 } };
    const startSec = transcodeOfferStartSec(viewer);
    viewer.player.currentTime = 0;
    expect(startSec).toBe(120.5);
  });
  it('uses the media element before Plyr is available and handles unplayed previews', () => {
    expect(transcodeOfferStartSec({ mediaElement: { currentTime: 15 } })).toBe(15);
    expect(transcodeOfferStartSec({})).toBe(0);
    expect(transcodeOfferStartSec({ player: { currentTime: NaN } })).toBe(0);
    expect(transcodeOfferStartSec({ player: { currentTime: -1 } })).toBe(0);
    expect(transcodeOfferStartSec(null)).toBeNull();
  });

  it('retains the requested HLS seek when capacity is reported before seeking', () => {
    const replacement = { player: { currentTime: 0 }, mediaElement: { currentTime: 0 } };
    expect(transcodeOfferStartSec(replacement, { hlsStartSec: 120 })).toBe(120);
  });

  it('preserves a genuine zero HLS seek and does not substitute an invalid one', () => {
    const viewer = { player: { currentTime: 120 } };
    expect(transcodeOfferStartSec(viewer, { hlsStartSec: 0 })).toBe(0);
    expect(transcodeOfferStartSec(viewer, { hlsStartSec: NaN })).toBeNull();
  });
});

describe('native video dimensions', () => {
  const noPicture = { videoWidth: 0, videoHeight: 0, duration: 120 };

  it('does not interpret audio-only MP4 or unknown stream metadata as a failed video', () => {
    expect(hasMissingNativeVideoDimensions(noPicture, { audioCodec: 'aac' })).toBe(false);
    expect(hasMissingNativeVideoDimensions(noPicture)).toBe(false);
    expect(hasMissingNativeVideoDimensions(noPicture, { videoCodec: 'unknown', audioCodec: 'aac' })).toBe(false);
  });

  it('offers fallback for a known video stream with no picture', () => {
    expect(hasMissingNativeVideoDimensions(noPicture, { videoCodec: 'h264', audioCodec: 'aac' })).toBe(true);
    expect(hasMissingNativeVideoDimensions(noPicture, { videoCodec: 'av1' })).toBe(true);
  });

  it('ignores normal video dimensions and incomplete or invalid media metadata', () => {
    const meta = { videoCodec: 'h264' };
    expect(hasMissingNativeVideoDimensions({ ...noPicture, videoWidth: 1920, videoHeight: 1080 }, meta)).toBe(false);
    expect(hasMissingNativeVideoDimensions({ ...noPicture, duration: 0 }, meta)).toBe(false);
    expect(hasMissingNativeVideoDimensions({ ...noPicture, duration: NaN }, meta)).toBe(false);
    expect(hasMissingNativeVideoDimensions(null, meta)).toBe(false);
  });
});

describe('requested HLS mode and return to native playback', () => {
  it.each(TRANSCODE_HLS_MODES)('honors explicit %s before checking native playback', (requestedMode) => {
    expect(resolveInitialTranscodeMode({ enabled: true, requestedMode })).toBe(requestedMode);
    expect(resolveInitialTranscodeMode({ enabled: false, requestedMode })).toBe('native');
  });

  it('uses the preferred profile only when HLS startup was requested', () => {
    expect(resolveInitialTranscodeMode({ enabled: true, preferredMode: 'balanced' })).toBe('native');
    expect(resolveInitialTranscodeMode({ enabled: true, startTranscode: true, preferredMode: 'balanced' })).toBe('balanced');
    expect(resolveInitialTranscodeMode({ enabled: true, startTranscode: true, preferredMode: 'balanced', requestedMode: 'quality' })).toBe('quality');
  });

  it('defers proactive checks to explicit HLS URLs but allows actual native failures', () => {
    const requestedMode = 'quality';
    expect(canDeliverNativeTranscodeOffer({ proactive: true, requestedMode })).toBe(false);
    expect(canDeliverNativeTranscodeOffer({ requestedMode })).toBe(true);
    expect(canDeliverNativeTranscodeOffer({ requestedMode, hlsMode: true })).toBe(false);
  });

  it('blocks offers during startup, active HLS and manual switches', () => {
    for (const guard of ['activationPending', 'switching', 'hlsMode']) {
      expect(canDeliverNativeTranscodeOffer({ [guard]: true })).toBe(false);
    }
  });

  it('permits a manual offer after switching Off without another automatic activation', () => {
    const status = { enabled: true, canStart: true };
    expect(canDeliverNativeTranscodeOffer({ activationPending: true, hlsMode: true })).toBe(false);
    expect(canDeliverNativeTranscodeOffer({ switching: true })).toBe(false);
    expect(canDeliverNativeTranscodeOffer({ requestedMode: 'quality' })).toBe(true);
    expect(shouldAutoStartTranscode(status, { attempted: true })).toBe(false);
  });
});
