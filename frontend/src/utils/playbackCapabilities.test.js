import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { negotiatePlayback } from './playbackCapabilities.js';

vi.mock('hls.js', () => ({ default: { isSupported: () => true } }));

const stream = {
  hasVideo: true, videoCodec: 'av1', videoCodecString: 'av01.0.13M.10',
  width: 3840, height: 2160, videoBitrate: 18000000, frameRate: '24000/1001',
  colorPrimaries: 'bt2020', colorTransfer: 'smpte2084',
  hasAudio: true, audioCodec: 'aac', audioProfile: 'LC', channels: 6, sampleRate: 48000,
};
const probe = (changes = {}, name = 'clip.mkv') => negotiatePlayback({
  revision: 'r1', stream: { ...stream, ...changes },
}, name);

describe('playback negotiation', () => {
  let decode;
  let mse;
  let native;
  beforeEach(() => {
    decode = vi.fn(async () => ({ supported: true, powerEfficient: false }));
    mse = vi.fn(() => true);
    vi.stubGlobal('MediaSource', { isTypeSupported: mse });
    vi.stubGlobal('navigator', { mediaCapabilities: { decodingInfo: decode } });
    native = vi.spyOn(HTMLMediaElement.prototype, 'canPlayType').mockReturnValue('probably');
  });
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    vi.useRealTimers();
  });

  it('uses the real 10-bit HDR and multichannel configurations', async () => {
    expect((await probe()).direct).toBe(true);
    expect(decode).toHaveBeenCalledWith({ type: 'media-source', video: {
      contentType: 'video/mp4; codecs="av01.0.13M.10"', width: 3840, height: 2160,
      bitrate: 18000000, framerate: 24000 / 1001, colorGamut: 'rec2020', transferFunction: 'pq',
    } });
    expect(decode).toHaveBeenCalledWith({ type: 'media-source', audio: {
      contentType: 'audio/mp4; codecs="mp4a.40.2"', channels: '6', samplerate: 48000,
    } });
  });

  it('preserves video when DTS fails despite an optimistic container answer', async () => {
    decode.mockImplementation(async ({ audio }) => ({ supported: !audio?.contentType.includes('dts') }));
    expect(await probe({ audioCodec: 'dts' })).toEqual({
      direct: false, support: { revision: 'r1', video: true, audio: false },
    });
  });

  it('separates direct file support from remux and numeric AAC profiles', async () => {
    native.mockReturnValue('');
    expect(await probe({ audioProfile: '1' })).toEqual({
      direct: false, support: { revision: 'r1', video: true, audio: true },
    });
  });

  it('honors negative decoder results including when MSE accepts a type', async () => {
    decode.mockImplementation(async ({ video }) => ({ supported: !video }));
    const result = await probe({ videoCodec: 'hevc', videoCodecString: 'hvc1.2.4.L153.B0' });
    expect(result.direct).toBe(false);
    expect(result.support).toMatchObject({ video: false, audio: true });
  });

  it('distinguishes HDR display support from 10-bit decoding', async () => {
    decode.mockImplementation(async ({ video }) => ({ supported: !video?.transferFunction }));
    expect((await probe()).support.video).toBe(true);
    expect(decode.mock.calls.filter(([c]) => c.video).every(([c]) => c.video.contentType.includes('.10'))).toBe(true);
  });

  it('does not claim MSE support after a negative type check', async () => {
    mse.mockImplementation(type => !type.includes('av01'));
    expect((await probe()).support.video).toBe(false);
  });

  it('uses type checks if decodingInfo throws or hangs', async () => {
    decode.mockRejectedValue(new TypeError());
    expect((await probe()).support.video).toBe(true);
    vi.useFakeTimers();
    decode.mockImplementation(() => new Promise(() => {}));
    const pending = probe();
    await vi.advanceTimersByTimeAsync(1300);
    expect((await pending).support.audio).toBe(true);
  });

  it('leaves absent tracks and incomplete decoder records unknown', async () => {
    expect(await probe({ hasAudio: false, videoCodecString: '' })).toEqual({
      direct: null, support: { revision: 'r1' },
    });
  });

  it('handles native HLS without MediaSource or MediaCapabilities', async () => {
    vi.stubGlobal('MediaSource', undefined);
    vi.stubGlobal('navigator', {});
    native.mockImplementation(type => type.includes('matroska') ? '' : 'probably');
    expect((await probe({ hasAudio: false })).support).toEqual({ revision: 'r1', video: true });
  });
});
