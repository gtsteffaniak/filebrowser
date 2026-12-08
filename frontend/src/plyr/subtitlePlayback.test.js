import { afterEach, describe, expect, it, vi } from 'vitest';
import { getSubtitleContent, getSubtitleWindow } from '@/api/media.ts';
import { SubtitlePlayback } from './subtitlePlayback.js';

vi.mock('@/api/media.ts', () => ({
  getSubtitleContent: vi.fn(),
  getSubtitleWindow: vi.fn(),
}));

const english = { name: 'English', embedded: true };
const spanish = { name: 'Spanish', embedded: true };
const makeTrack = () => ({ addCue: vi.fn(), removeCue: vi.fn() });
const windowContent = 'WEBVTT\n\n00:10.000 --> 00:14.000\nAcross the boundary\n';

afterEach(() => {
  vi.clearAllMocks();
  vi.unstubAllGlobals();
});

describe('incremental subtitle playback', () => {
  it('leaves subtitle content untouched with captions off', () => {
    const playback = new SubtitlePlayback('source', '/video.mkv');
    playback.update({ playlist: 'id', time: 12 });
    expect(getSubtitleWindow).not.toHaveBeenCalled();
    expect(getSubtitleContent).not.toHaveBeenCalled();
  });

  it('requests bounded embedded windows in native playback without a session', async () => {
    const playback = new SubtitlePlayback('source', '/video.mp4');
    const track = makeTrack();
    getSubtitleWindow.mockResolvedValue('WEBVTT\n');
    playback.update({ subtitle: english, track, time: 27 });
    expect(getSubtitleWindow.mock.calls[0].slice(2, 6)).toEqual(['English', 24, '', '']);
    await vi.waitFor(() => expect(playback.pending).toBeNull());
    playback.update({ subtitle: english, track, time: 73, seek: true });
    expect(getSubtitleWindow.mock.calls[1].slice(2, 6)).toEqual(['English', 72, '', '']);
    await vi.waitFor(() => expect(playback.pending).toBeNull());
    expect(getSubtitleContent).not.toHaveBeenCalled();
    playback.dispose();
  });

  it('does not request embedded windows while waiting for HLS', () => {
    const playback = new SubtitlePlayback('source', '/video.mkv');
    playback.update({ subtitle: english, track: makeTrack(), time: 27, awaitingPlaylist: true });
    expect(getSubtitleWindow).not.toHaveBeenCalled();
    expect(getSubtitleContent).not.toHaveBeenCalled();
  });

  it('aborts the old language and requests the new language at the playhead', async () => {
    const playback = new SubtitlePlayback('source', '/video.mkv');
    const oldTrack = makeTrack();
    let finishOld;
    getSubtitleWindow.mockImplementationOnce(() => new Promise((resolve) => { finishOld = resolve; }));
    playback.update({ subtitle: english, track: oldTrack, playlist: 'id', time: 27 });
    const first = getSubtitleWindow.mock.calls[0];
    expect(first.slice(2, 5)).toEqual(['English', 24, 'id']);

    getSubtitleWindow.mockResolvedValueOnce('WEBVTT\n');
    playback.update({ subtitle: spanish, track: makeTrack(), playlist: 'id', time: 27 });
    expect(first[6].aborted).toBe(true);
    expect(getSubtitleWindow.mock.calls[1].slice(2, 5)).toEqual(['Spanish', 24, 'id']);
    finishOld(windowContent);
    await vi.waitFor(() => expect(playback.pending).toBeNull());
    expect(oldTrack.addCue).not.toHaveBeenCalled();
  });

  it('restarts pending extraction when the TextTrack is replaced', async () => {
    const playback = new SubtitlePlayback('source', '/video.mp4');
    const oldTrack = makeTrack();
    let finishOld;
    getSubtitleWindow.mockImplementationOnce(() => new Promise((resolve) => { finishOld = resolve; }));
    playback.update({ subtitle: english, track: oldTrack, time: 27 });
    const first = getSubtitleWindow.mock.calls[0];
    getSubtitleWindow.mockResolvedValueOnce('WEBVTT\n');
    playback.update({ subtitle: english, track: makeTrack(), time: 27 });
    expect(first[6].aborted).toBe(true);
    expect(getSubtitleWindow).toHaveBeenCalledTimes(2);
    finishOld(windowContent);
    await vi.waitFor(() => expect(playback.pending).toBeNull());
    expect(oldTrack.addCue).not.toHaveBeenCalled();
    playback.dispose();
  });

  it('keeps a displayed cue across windows during continuous playback', async () => {
    vi.stubGlobal('VTTCue', class {
      constructor(start, end, text) {
        this.startTime = start;
        this.endTime = end;
        this.text = text;
      }
    });
    const playback = new SubtitlePlayback('source', '/video.mkv');
    const track = makeTrack();
    const selection = { subtitle: english, playlist: 'id', track };
    getSubtitleWindow.mockResolvedValue(windowContent);
    playback.update({ ...selection, time: 10 });
    await vi.waitFor(() => expect(playback.pending).toBeNull());
    playback.update({ ...selection, time: 12.5 });
    expect(track.removeCue).not.toHaveBeenCalled();
    expect(track.addCue).toHaveBeenCalledWith(expect.objectContaining({ startTime: 10, endTime: 14 }));
    expect(getSubtitleWindow.mock.calls[1][3]).toBe(12);
    await vi.waitFor(() => expect(playback.pending).toBeNull());
    expect(track.addCue).toHaveBeenCalledTimes(1);
    playback.dispose();
  });
});
