import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { TranscodePlaybackController } from './transcodePlaybackController.js';
import { attachHlsToVideo } from './hlsAdapter.js';
import { probeHlsVideo, startTranscodeSession } from '@/api/transcode.js';

vi.mock('hls.js', () => ({ default: { isSupported: () => true } }));
vi.mock('./hlsAdapter.js', () => ({
  attachDeadlineMs: () => 45000,
  attachHlsToVideo: vi.fn(),
}));
vi.mock('@/api/transcode.js', () => ({
  probeHlsVideo: vi.fn(),
  startTranscodeSession: vi.fn(),
  stopTranscodeSession: vi.fn(async () => {}),
}));

describe('negotiated HLS startup', () => {
  let controller;
  let params;
  beforeEach(() => {
    vi.resetAllMocks();
    vi.stubGlobal('MediaSource', { isTypeSupported: () => true });
    controller = new TranscodePlaybackController();
    const video = document.createElement('video');
    params = {
      source: 's', path: '/clip.mkv', viewToken: 'grant', clientId: 'client',
      mode: 'quality', videoCodec: 'hevc', startSec: 21, getVideoElement: () => video,
      onFatal: vi.fn(), onRecoverPlayback: vi.fn(),
    };
    probeHlsVideo.mockResolvedValue({ codec: 'hvc1.1.6.L60.90', revision: 'rev' });
    startTranscodeSession.mockResolvedValue({ id: 'session' });
    attachHlsToVideo.mockResolvedValue({ cleanup: vi.fn() });
  });
  afterEach(() => {
    controller.dispose();
    vi.unstubAllGlobals();
  });

  it.each(['mediaError', 'networkError', 'TranscodeRecoverError'])('replaces a failed copy once on %s', async type => {
    attachHlsToVideo.mockImplementationOnce(async ({ onFatal, onRecoverPlayback }) => {
      if (type === 'TranscodeRecoverError') {
        await onRecoverPlayback({ sessionId: 'session' });
        throw Object.assign(new Error('recover'), { name: type });
      }
      const failure = { fatal: true, type };
      onFatal(failure);
      throw failure;
    });
    expect((await controller.start(params)).ok).toBe(true);
    expect(probeHlsVideo).toHaveBeenCalledOnce();
    expect(startTranscodeSession).toHaveBeenCalledTimes(2);
    expect(startTranscodeSession.mock.calls[0][0].copyVideoRevision).toBe('rev');
    expect(startTranscodeSession.mock.calls[1][0]).toMatchObject({
      copyVideoRevision: undefined, replaceSessionId: 'session', startSec: 21, clientId: 'client',
    });
    expect(params.onFatal).not.toHaveBeenCalled();
    expect(params.onRecoverPlayback).not.toHaveBeenCalled();
  });

  it('does not loop after two failed attempts', async () => {
    attachHlsToVideo.mockRejectedValue({ type: 'mediaError', fatal: true });
    expect((await controller.start(params)).ok).toBe(false);
    expect(startTranscodeSession).toHaveBeenCalledTimes(2);
  });

  it('avoids a probe on a cold H.264 start', async () => {
    await controller.start({ ...params, videoCodec: 'h264' });
    expect(probeHlsVideo).not.toHaveBeenCalled();
    expect(startTranscodeSession).toHaveBeenCalledOnce();
  });

  it('does not start a session after disposal during the probe', async () => {
    probeHlsVideo.mockImplementationOnce(async () => {
      controller.dispose();
      return { codec: 'hvc1.1.6.L60.90', revision: 'rev' };
    });
    expect((await controller.start(params)).ok).toBe(false);
    expect(startTranscodeSession).not.toHaveBeenCalled();
  });
});
