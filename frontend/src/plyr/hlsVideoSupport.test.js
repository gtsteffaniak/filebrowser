import { afterEach, describe, expect, it, vi } from 'vitest';
import { probeHlsVideo } from '@/api/transcode.js';
import { canNegotiateVideo, supportedVideoRevision } from './hlsVideoSupport.js';

vi.mock('hls.js', () => ({ default: { isSupported: () => true } }));
vi.mock('@/api/transcode.js', () => ({ probeHlsVideo: vi.fn() }));

describe('HLS video negotiation', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.clearAllMocks();
  });

  it('avoids probing native playback, constrained profiles and default codecs', () => {
    vi.stubGlobal('MediaSource', { isTypeSupported: () => true });
    for (const mode of ['native', 'balanced', 'datasaver']) {
      expect(canNegotiateVideo(mode, 'hevc')).toBe(false);
    }
    expect(canNegotiateVideo('quality', 'h264')).toBe(false);
    expect(canNegotiateVideo('quality', undefined)).toBe(false);
    expect(canNegotiateVideo('quality', 'HEVC')).toBe(true);
    vi.stubGlobal('MediaSource', undefined);
    expect(canNegotiateVideo('quality', 'hevc')).toBe(false);
  });

  it('requires the specific decoder configuration and compatible output pair', async () => {
    const isTypeSupported = vi.fn().mockReturnValue(true);
    vi.stubGlobal('MediaSource', { isTypeSupported });
    probeHlsVideo.mockResolvedValue({ codec: 'av01.0.13M.10', revision: 'v1' });
    expect(await supportedVideoRevision({})).toBe('v1');
    expect(isTypeSupported).toHaveBeenCalledWith('video/mp4; codecs="av01.0.13M.10,mp4a.40.2"');
    isTypeSupported.mockReturnValueOnce(true).mockReturnValueOnce(false);
    expect(await supportedVideoRevision({})).toBeUndefined();
    probeHlsVideo.mockRejectedValueOnce(new Error('timeout'));
    expect(await supportedVideoRevision({})).toBeUndefined();
  });
});
