import { describe, expect, it, vi } from 'vitest';
import { canBrowserPlayNative, needsTranscodeFirst } from './canBrowserPlayNative.js';

describe('canBrowserPlayNative', () => {
  it('does not blanket-reject mkv by extension when container support is unknown', () => {
    const result = canBrowserPlayNative({ fileName: 'clip.mkv' });
    expect([false, null]).toContain(result);
    if (result === false) {
      expect(needsTranscodeFirst({ fileName: 'clip.mkv' })).toBe(true);
    }
  });

  it('allows mp4 extension as unknown/native-first', () => {
    expect(canBrowserPlayNative({ fileName: 'clip.mp4' })).toBeNull();
  });

  it('rejects matroska mime without codec metadata when browser says no', () => {
    const video = document.createElement('video');
    if (video.canPlayType('video/x-matroska') === '') {
      expect(canBrowserPlayNative({ mimeType: 'video/x-matroska', fileName: 'clip.mkv' })).toBe(false);
    }
  });

  it('rejects wmv by extension', () => {
    expect(canBrowserPlayNative({ fileName: 'clip.wmv' })).toBe(false);
    expect(needsTranscodeFirst({ fileName: 'clip.wmv' })).toBe(true);
  });
});

it('recommends HLS when AV1 video is playable but DTS audio is rejected', () => {
  const probe = vi.spyOn(HTMLMediaElement.prototype, 'canPlayType').mockImplementation((mime) => (
    mime.includes('dts') ? '' : 'probably'
  ));
  try {
    expect(needsTranscodeFirst({ fileName: 'clip.mkv', videoCodec: 'av1', audioCodec: 'dts' })).toBe(true);
    expect(needsTranscodeFirst({ fileName: 'clip.mkv', videoCodec: 'av1', audioCodec: 'aac' })).toBe(false);
  } finally {
    probe.mockRestore();
  }
});
