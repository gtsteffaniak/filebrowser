import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { closeMediaAudioGraph, setMediaPitchRatio, unshiftedElement } from "../mediaAudioGraph.ts";
import { createPitchShifter, type PitchShifter } from "../pitchShifter.ts";

vi.mock("../pitchShifter.ts", () => ({ createPitchShifter: vi.fn() }));

class FakeAudioContext {
  state = "running";
  destination = {};
  close = () => Promise.resolve();
  createMediaElementSource = () => ({ connect: vi.fn(), disconnect: vi.fn() });
}

const fakeShifter = (): PitchShifter => ({
  input: {} as AudioNode,
  output: { connect: vi.fn(), disconnect: vi.fn() } as unknown as AudioNode,
  setRatio: vi.fn(),
  reset: vi.fn(),
  deactivate: vi.fn(),
  dispose: vi.fn(),
});

const settle = () => new Promise((resolve) => {
  setTimeout(resolve);
});

describe("pitch shift delivery", () => {
  let element: HTMLAudioElement;

  beforeEach(() => {
    element = document.createElement("audio");
    vi.stubGlobal("AudioContext", FakeAudioContext);
    vi.spyOn(console, "warn").mockImplementation(() => {});
  });

  afterEach(() => {
    closeMediaAudioGraph(element);
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it("reports a worklet that fails to load, until a retry succeeds", async () => {
    vi.mocked(createPitchShifter).mockRejectedValueOnce(new Error("load failed")).mockResolvedValue(fakeShifter());

    setMediaPitchRatio(element, 1.5);
    await settle();
    expect(unshiftedElement.value).toBe(element);

    setMediaPitchRatio(element, 1.5);
    await settle();
    expect(unshiftedElement.value).toBeNull();
  });

  it("reports a processor error after activation", async () => {
    let fail: (() => void) | undefined;
    vi.mocked(createPitchShifter).mockImplementation(async (_context, _profile, onError) => {
      fail = onError;
      return fakeShifter();
    });

    setMediaPitchRatio(element, 1.5);
    await settle();
    expect(unshiftedElement.value).toBeNull();

    fail?.();
    expect(unshiftedElement.value).toBe(element);
  });

  it("clears the report when no shift is wanted or the player closes", async () => {
    vi.mocked(createPitchShifter).mockRejectedValue(new Error("load failed"));

    setMediaPitchRatio(element, 1.5);
    await settle();
    setMediaPitchRatio(element, null);
    expect(unshiftedElement.value).toBeNull();

    setMediaPitchRatio(element, 1.5);
    await settle();
    closeMediaAudioGraph(element);
    expect(unshiftedElement.value).toBeNull();
  });
});
