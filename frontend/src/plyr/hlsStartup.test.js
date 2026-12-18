import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { TranscodePlaybackController } from './transcodePlaybackController.js';
import { attachHlsToVideo } from './hlsAdapter.js';
import { getTranscodeSessions, probeHlsVideo, startTranscodeSession } from '@/api/transcode.js';

vi.mock('hls.js', () => ({ default: { isSupported: () => true } }));
vi.mock('./hlsAdapter.js', () => ({
  attachDeadlineMs: vi.fn(() => 45000),
  attachHlsToVideo: vi.fn(),
}));
vi.mock('@/api/transcode.js', () => ({
  probeHlsVideo: vi.fn(),
  startTranscodeSession: vi.fn(),
  stopTranscodeSession: vi.fn(async () => {}),
  getTranscodeSessions: vi.fn(),
}));

import { attachDeadlineMs } from './hlsAdapter.js';

describe('negotiated HLS startup', () => {
  let controller;
  let params;
  let video;

  beforeEach(() => {
    vi.resetAllMocks();
    attachDeadlineMs.mockReturnValue(45000);
    vi.stubGlobal('MediaSource', { isTypeSupported: () => true });
    controller = new TranscodePlaybackController();
    video = document.createElement('video');
    params = {
      source: 's',
      path: '/clip.mkv',
      viewToken: 'grant',
      clientId: 'client',
      mode: 'quality',
      videoCodec: 'hevc',
      startSec: 21,
      getVideoElement: () => video,
      onFatal: vi.fn(),
      onShowError: vi.fn(),
      onCapacityStatus: vi.fn(),
      onRecoverPlayback: vi.fn(),
      onAttachNative: vi.fn(),
    };
    probeHlsVideo.mockResolvedValue({ codec: 'hvc1.1.6.L60.90', revision: 'rev' });
    startTranscodeSession.mockResolvedValue({ id: 'session' });
    attachHlsToVideo.mockResolvedValue({ cleanup: vi.fn() });
    getTranscodeSessions.mockResolvedValue({ enabled: true, sessions: [] });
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

  it('retries with encoding when the attach budget is exhausted on AttachTimeoutError', async () => {
    attachDeadlineMs.mockReturnValue(0);
    const timeoutErr = Object.assign(new Error('HLS attach timed out'), { name: 'AttachTimeoutError' });
    attachHlsToVideo.mockRejectedValue(timeoutErr);
    expect((await controller.start(params)).ok).toBe(false);
    expect(startTranscodeSession).toHaveBeenCalledTimes(2);
    expect(startTranscodeSession.mock.calls[1][0].copyVideoRevision).toBeUndefined();
  });

  it('surfaces a single terminal error when the encode replacement fails with HTTP 500', async () => {
    attachHlsToVideo.mockImplementationOnce(async ({ onFatal }) => {
      const failure = { fatal: true, type: 'mediaError' };
      onFatal(failure);
      throw failure;
    });
    startTranscodeSession
      .mockResolvedValueOnce({ id: 'session' })
      .mockRejectedValueOnce(Object.assign(new Error('server'), { status: 500 }));
    const result = await controller.start(params);
    expect(result).toMatchObject({ ok: false, reason: 'error' });
    expect(params.onFatal).not.toHaveBeenCalled();
    expect(params.onShowError).not.toHaveBeenCalled();
    expect(params.onAttachNative).not.toHaveBeenCalled();
  });

  it('does not negotiate again when recovery restores videoCodec after fallback', async () => {
    attachHlsToVideo.mockImplementationOnce(async ({ onFatal }) => {
      const failure = { fatal: true, type: 'mediaError' };
      onFatal(failure);
      throw failure;
    });
    attachHlsToVideo.mockResolvedValue({ cleanup: vi.fn() });
    expect((await controller.start(params)).ok).toBe(true);
    expect(probeHlsVideo).toHaveBeenCalledOnce();
    probeHlsVideo.mockClear();
    startTranscodeSession.mockClear();

    await controller.start({ ...params, videoCodec: 'hevc', replaceSessionId: 'session-2' });
    expect(probeHlsVideo).not.toHaveBeenCalled();
    expect(startTranscodeSession.mock.calls[0][0].copyVideoRevision).toBeUndefined();
  });

  it('negotiates again for a different file after fallback', async () => {
    attachHlsToVideo.mockRejectedValueOnce({ type: 'mediaError', fatal: true });
    attachHlsToVideo.mockResolvedValue({ cleanup: vi.fn() });
    await controller.start(params);
    probeHlsVideo.mockClear();
    startTranscodeSession.mockClear();

    await controller.start({ ...params, path: '/other.mkv' });
    expect(probeHlsVideo).toHaveBeenCalledOnce();
    expect(startTranscodeSession.mock.calls[0][0].copyVideoRevision).toBe('rev');
  });

  it('negotiates again after teardown following fallback', async () => {
    attachHlsToVideo.mockRejectedValueOnce({ type: 'mediaError', fatal: true });
    await controller.start(params);
    controller.teardownLocal();

    attachHlsToVideo.mockResolvedValue({ cleanup: vi.fn() });
    probeHlsVideo.mockClear();
    startTranscodeSession.mockClear();

    await controller.start(params);
    expect(probeHlsVideo).toHaveBeenCalledOnce();
  });

  it.each([409, 503])('preserves capacity handling when the encode replacement returns %s', async status => {
    attachHlsToVideo.mockRejectedValueOnce({ type: 'mediaError', fatal: true });
    startTranscodeSession
      .mockResolvedValueOnce({ id: 'session' })
      .mockRejectedValueOnce(Object.assign(new Error('limit'), { status }));
    const result = await controller.start(params);
    expect(result).toMatchObject({ ok: false, reason: 'capacity' });
    expect(params.onCapacityStatus).toHaveBeenCalled();
    expect(params.onFatal).not.toHaveBeenCalled();
    expect(params.onShowError).not.toHaveBeenCalled();
  });

  it('does not notify when the encode replacement is cancelled', async () => {
    attachHlsToVideo.mockImplementationOnce(async ({ onFatal }) => {
      const failure = { fatal: true, type: 'mediaError' };
      onFatal(failure);
      throw failure;
    });
    startTranscodeSession.mockResolvedValueOnce({ id: 'session' });
    attachHlsToVideo.mockImplementationOnce(async () => {
      controller.dispose();
      throw Object.assign(new Error('abort'), { name: 'AbortError' });
    });
    const result = await controller.start(params);
    expect(result).toMatchObject({ ok: false, reason: 'cancelled' });
    expect(params.onFatal).not.toHaveBeenCalled();
    expect(params.onShowError).not.toHaveBeenCalled();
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