import { afterEach, describe, expect, it, vi } from "vitest";
import { getSubtitleContent, getSubtitleWindow } from "@/api/media.ts";
import type { SubtitleTrack } from "@/types/media.ts";
import { SubtitlePlayback } from "../subtitlePlayback.ts";

vi.mock("@/api/media.ts", () => ({
  getSubtitleContent: vi.fn(),
  getSubtitleWindow: vi.fn(),
}));

const english: SubtitleTrack = { name: "English", embedded: true };
const spanish: SubtitleTrack = { name: "Spanish", embedded: true };
const makeTrack = () => ({ addCue: vi.fn(), removeCue: vi.fn() });
const windowCall = (index: number) => {
  const call = vi.mocked(getSubtitleWindow).mock.calls[index];
  if (!call) throw new Error(`getSubtitleWindow call ${index} was not made`);
  return call;
};
const windowContent = "WEBVTT\n\n00:10.000 --> 00:14.000\nAcross the boundary\n";

afterEach(() => {
  vi.useRealTimers();
  vi.resetAllMocks();
  vi.unstubAllGlobals();
});

describe("incremental subtitle playback", () => {
  it("leaves subtitle content untouched with captions off", () => {
    const playback = new SubtitlePlayback("source", "/video.mkv");
    playback.update({ time: 12 });
    expect(getSubtitleWindow).not.toHaveBeenCalled();
    expect(getSubtitleContent).not.toHaveBeenCalled();
  });

  it("requests bounded embedded windows in native playback without a transcode session", async () => {
    const playback = new SubtitlePlayback("source", "/video.mp4");
    const track = makeTrack();
    vi.mocked(getSubtitleWindow).mockResolvedValue("WEBVTT\n");
    playback.update({ subtitle: english, track, time: 27 });
    expect(windowCall(0).slice(2, 4)).toEqual(["English", 24]);
    await vi.waitFor(() => expect(playback.pending).toBeNull());
    playback.update({ subtitle: english, track, time: 73, seek: true });
    expect(windowCall(1).slice(2, 4)).toEqual(["English", 72]);
    await vi.waitFor(() => expect(playback.pending).toBeNull());
    expect(getSubtitleContent).not.toHaveBeenCalled();
    playback.dispose();
  });

  it("does not request embedded windows while waiting for playback", () => {
    const playback = new SubtitlePlayback("source", "/video.mkv");
    playback.update({ subtitle: english, track: makeTrack(), time: 27, awaitingPlayback: true });
    expect(getSubtitleWindow).not.toHaveBeenCalled();
    expect(getSubtitleContent).not.toHaveBeenCalled();
  });

  it("aborts the old language and requests the new language at the playhead", async () => {
    const playback = new SubtitlePlayback("source", "/video.mkv");
    const oldTrack = makeTrack();
    let finishOld: (value: string) => void = () => {};
    vi.mocked(getSubtitleWindow).mockImplementationOnce(() => new Promise((resolve) => { finishOld = resolve; }));
    playback.update({ subtitle: english, track: oldTrack, time: 27 });
    const first = windowCall(0);
    expect(first.slice(2, 4)).toEqual(["English", 24]);

    vi.mocked(getSubtitleWindow).mockResolvedValueOnce("WEBVTT\n");
    playback.update({ subtitle: spanish, track: makeTrack(), time: 27 });
    expect(first[4].aborted).toBe(true);
    expect(windowCall(1).slice(2, 4)).toEqual(["Spanish", 24]);
    finishOld(windowContent);
    await vi.waitFor(() => expect(playback.pending).toBeNull());
    expect(oldTrack.addCue).not.toHaveBeenCalled();
  });

  it("restarts pending extraction when the TextTrack is replaced", async () => {
    const playback = new SubtitlePlayback("source", "/video.mp4");
    const oldTrack = makeTrack();
    let finishOld: (value: string) => void = () => {};
    vi.mocked(getSubtitleWindow).mockImplementationOnce(() => new Promise((resolve) => { finishOld = resolve; }));
    playback.update({ subtitle: english, track: oldTrack, time: 27 });
    const first = windowCall(0);
    vi.mocked(getSubtitleWindow).mockResolvedValueOnce("WEBVTT\n");
    playback.update({ subtitle: english, track: makeTrack(), time: 27 });
    expect(first[4].aborted).toBe(true);
    expect(getSubtitleWindow).toHaveBeenCalledTimes(2);
    finishOld(windowContent);
    await vi.waitFor(() => expect(playback.pending).toBeNull());
    expect(oldTrack.addCue).not.toHaveBeenCalled();
    playback.dispose();
  });

  it("keeps a displayed cue across windows during continuous playback", async () => {
    vi.stubGlobal("VTTCue", class {
      startTime: number;
      endTime: number;
      text: string;
      constructor(start: number, end: number, text: string) {
        this.startTime = start;
        this.endTime = end;
        this.text = text;
      }
    });
    const playback = new SubtitlePlayback("source", "/video.mkv");
    const track = makeTrack();
    const selection = { subtitle: english, track };
    vi.mocked(getSubtitleWindow).mockResolvedValue(windowContent);
    playback.update({ ...selection, time: 10 });
    await vi.waitFor(() => expect(playback.pending).toBeNull());
    playback.update({ ...selection, time: 12.5 });
    expect(track.removeCue).not.toHaveBeenCalled();
    expect(track.addCue).toHaveBeenCalledWith(expect.objectContaining({ startTime: 10, endTime: 14 }));
    expect(windowCall(1)[3]).toBe(12);
    await vi.waitFor(() => expect(playback.pending).toBeNull());
    expect(track.addCue).toHaveBeenCalledTimes(1);
    playback.dispose();
  });
  it("retries a failed paused seek without another playback event", async () => {
    vi.useFakeTimers();
    const playback = new SubtitlePlayback("source", "/video.mkv");
    const track = makeTrack();
    vi.mocked(getSubtitleWindow).mockRejectedValueOnce(new Error("temporary failure"))
      .mockResolvedValue("WEBVTT\n");
    playback.update({ subtitle: english, track, time: 73, seek: true });
    await vi.advanceTimersByTimeAsync(1999);
    expect(getSubtitleWindow).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(1);
    expect(getSubtitleWindow).toHaveBeenCalledTimes(2);
    expect(windowCall(1).slice(2, 4)).toEqual(["English", 72]);
    expect(playback.pending).toBeNull();
    await vi.advanceTimersByTimeAsync(4000);
    expect(getSubtitleWindow).toHaveBeenCalledTimes(2);
    playback.dispose();
  });

  it("uses the latest playhead and does not duplicate a scheduled retry", async () => {
    vi.useFakeTimers();
    const playback = new SubtitlePlayback("source", "/video.mkv");
    const track = makeTrack();
    vi.mocked(getSubtitleWindow).mockRejectedValueOnce(new Error("temporary failure"))
      .mockResolvedValue("WEBVTT\n");
    playback.update({ subtitle: english, track, time: 27 });
    await vi.advanceTimersByTimeAsync(1000);
    playback.update({ subtitle: english, track, time: 49 });
    expect(getSubtitleWindow).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(1000);
    expect(getSubtitleWindow).toHaveBeenCalledTimes(2);
    expect(windowCall(1).slice(2, 4)).toEqual(["English", 48]);
    playback.dispose();
  });

  it.each(["seek", "language", "track", "captions off", "dispose"])(
    "cancels the obsolete retry on %s", async (action) => {
      vi.useFakeTimers();
      const playback = new SubtitlePlayback("source", "/video.mkv");
      const track = makeTrack();
      vi.mocked(getSubtitleWindow).mockRejectedValueOnce(new Error("temporary failure"))
        .mockResolvedValue("WEBVTT\n");
      playback.update({ subtitle: english, track, time: 27 });
      await vi.advanceTimersByTimeAsync(1000);
      expect(getSubtitleWindow).toHaveBeenCalledTimes(1);
      expect(vi.getTimerCount()).toBe(1);

      if (action === "seek") playback.update({ subtitle: english, track, time: 73, seek: true });
      else if (action === "language") playback.update({ subtitle: spanish, track, time: 27 });
      else if (action === "track") playback.update({ subtitle: english, track: makeTrack(), time: 27 });
      else if (action === "captions off") playback.update({ time: 27 });
      else if (action === "dispose") playback.dispose();

      const expected = ["captions off", "dispose"].includes(action) ? 1 : 2;
      expect(getSubtitleWindow).toHaveBeenCalledTimes(expected);
      expect(vi.getTimerCount()).toBe(0);
      await vi.advanceTimersByTimeAsync(4000);
      expect(getSubtitleWindow).toHaveBeenCalledTimes(expected);
      playback.dispose();
    },
  );

  it("does not schedule a retry when an obsolete request rejects after cancellation", async () => {
    vi.useFakeTimers();
    const playback = new SubtitlePlayback("source", "/video.mkv");
    let rejectOld: (reason: Error) => void = () => {};
    vi.mocked(getSubtitleWindow).mockImplementationOnce(() => new Promise((_resolve, reject) => {
      rejectOld = reject;
    })).mockResolvedValue("WEBVTT\n");
    playback.update({ subtitle: english, track: makeTrack(), time: 27 });
    playback.update({ subtitle: spanish, track: makeTrack(), time: 27 });
    rejectOld(new Error("aborted"));
    await vi.advanceTimersByTimeAsync(4000);
    expect(getSubtitleWindow).toHaveBeenCalledTimes(2);
    expect(vi.getTimerCount()).toBe(0);
    playback.dispose();
  });

});
