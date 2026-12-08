import { describe, expect, it } from 'vitest';
import {
  TRANSCODE_HLS_MODES,
  TRANSCODE_MODES,
  isTranscodeHlsMode,
  normalizeTranscodeMode,
  normalizeTranscodeSessionStatus,
  shouldAutoStartTranscode,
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
