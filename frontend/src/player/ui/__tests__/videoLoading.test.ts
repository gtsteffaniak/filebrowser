import { describe, expect, it } from "vitest";
import { enableVideoLoadingIndicator } from "@/player/ui/videoLoading.ts";

function fakePlayer() {
  const video = document.createElement("video");
  const state = {
    paused: true,
    readyState: HTMLMediaElement.HAVE_NOTHING as number,
    networkState: HTMLMediaElement.NETWORK_IDLE as number,
  };
  for (const key of Object.keys(state) as (keyof typeof state)[]) {
    Object.defineProperty(video, key, { get: () => state[key] });
  }
  Object.defineProperty(video, "currentSrc", { get: () => "video.mp4" });
  return {
    video,
    media: state,
    emit: (evt: string) => video.dispatchEvent(new Event(evt)),
  };
}

function startPlayback() {
  const fake = fakePlayer();
  const states: boolean[] = [];
  enableVideoLoadingIndicator(fake.video, (show) => {
    states.push(show);
  });
  fake.emit("play");
  fake.media.readyState = HTMLMediaElement.HAVE_ENOUGH_DATA;
  fake.media.networkState = HTMLMediaElement.NETWORK_LOADING;
  fake.emit("playing");
  return { fake, states };
}

describe("video loading indicator", () => {
  it("stays hidden when the fetch stalls but playback continues from the buffer", () => {
    const { fake, states } = startPlayback();
    fake.emit("stalled");
    expect(states.at(-1)).toBe(false);
  });

  it("shows while playback waits for data", () => {
    const { fake, states } = startPlayback();
    fake.media.readyState = HTMLMediaElement.HAVE_CURRENT_DATA;
    fake.emit("waiting");
    expect(states.at(-1)).toBe(true);
  });

  it("stays hidden after an explicit pause while buffering", () => {
    const { fake, states } = startPlayback();
    fake.media.readyState = HTMLMediaElement.HAVE_CURRENT_DATA;
    fake.emit("waiting");
    expect(states.at(-1)).toBe(true);
    fake.emit("pause");
    expect(states.at(-1)).toBe(false);
    fake.media.readyState = HTMLMediaElement.HAVE_ENOUGH_DATA;
    fake.emit("canplay");
    expect(states.at(-1)).toBe(false);
  });
});
