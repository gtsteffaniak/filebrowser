import { describe, expect, it } from "vitest";
import { MAX_PITCH_RATIO, MIN_PITCH_RATIO, MUSIC_PROFILE, VIDEO_PROFILE, WsolaPitchShifter } from "../wsolaPitchShifter.ts";

const SAMPLE_RATE = 48000;
const QUANTUM = 128;

function sine(frequency: number, seconds: number): Float32Array {
  const samples = new Float32Array(Math.round(seconds * SAMPLE_RATE));
  for (let i = 0; i < samples.length; i++) samples[i] = 0.5 * Math.sin((2 * Math.PI * frequency * i) / SAMPLE_RATE);
  return samples;
}

function shift(input: Float32Array, ratio: number, profile = MUSIC_PROFILE): Float32Array {
  const shifter = new WsolaPitchShifter(SAMPLE_RATE, 1, profile);
  shifter.setRatio(ratio);
  const output = new Float32Array(input.length);
  for (let start = 0; start < input.length; start += QUANTUM) {
    const length = Math.min(QUANTUM, input.length - start);
    const chunk = new Float32Array(length);
    shifter.process([input.subarray(start, start + length)], [chunk], length);
    output.set(chunk, start);
  }
  return output;
}

/** Frequency of the strongest component, from the zero crossings of the tail of the signal */
function dominantFrequency(samples: Float32Array): number {
  let crossings = 0;
  let first = -1;
  let last = -1;
  for (let i = 1; i < samples.length; i++) {
    if ((samples[i - 1] ?? 0) < 0 && (samples[i] ?? 0) >= 0) {
      if (first < 0) first = i;
      last = i;
      crossings++;
    }
  }
  return ((crossings - 1) * SAMPLE_RATE) / (last - first);
}

describe(WsolaPitchShifter, () => {
  it.each([0.5, 0.75, 1.5, 2])("moves a 440 Hz tone by a ratio of %s", (ratio) => {
    const output = shift(sine(440, 2), ratio);
    const tail = output.subarray(SAMPLE_RATE);
    expect(dominantFrequency(tail)).toBeCloseTo(440 * ratio, -0.5);
  });

  it.each([
    ["music", MUSIC_PROFILE],
    ["video", VIDEO_PROFILE],
  ])("shifts with the %s profile", (_name, profile) => {
    const tail = shift(sine(440, 2), 0.8, profile).subarray(SAMPLE_RATE);
    expect(dominantFrequency(tail)).toBeCloseTo(440 * 0.8, -0.5);
  });

  it.each([0.1, 0.3, 4, 12])("handles the extreme ratio %s without gaps or non-finite samples", (ratio) => {
    const output = shift(sine(220, 2), ratio).subarray(SAMPLE_RATE);
    expect(output.every(Number.isFinite)).toBe(true);
    const peak = output.reduce((max, value) => Math.max(max, Math.abs(value)), 0);
    expect(peak).toBeGreaterThan(0.2);
  });

  it("keeps the level of the signal", () => {
    const output = shift(sine(440, 2), 1.5).subarray(SAMPLE_RATE);
    const peak = output.reduce((max, value) => Math.max(max, Math.abs(value)), 0);
    expect(peak).toBeGreaterThan(0.45);
    expect(peak).toBeLessThan(0.58);
  });

  it("keeps the high frequencies of a signal that is dominated by bass", () => {
    // A bass-heavy mix with a bright tone on top: matching splices on the raw signal lines up only the bass
    // and smears the highs, so the tone's energy leaks out of its own frequency
    const input = new Float32Array(SAMPLE_RATE * 3);
    for (let i = 0; i < input.length; i++) {
      const t = i / SAMPLE_RATE;
      input[i] = 0.5 * Math.sin(2 * Math.PI * 47 * t) + 0.15 * Math.sin(2 * Math.PI * 3100 * t) + 0.1 * Math.sin(2 * Math.PI * 4700 * t);
    }
    const tail = shift(input, 1.25).subarray(SAMPLE_RATE);
    const goertzel = (frequency: number) => {
      let re = 0;
      let im = 0;
      for (let i = 0; i < tail.length; i++) {
        re += (tail[i] ?? 0) * Math.cos((2 * Math.PI * frequency * i) / SAMPLE_RATE);
        im += (tail[i] ?? 0) * Math.sin((2 * Math.PI * frequency * i) / SAMPLE_RATE);
      }
      return (re * re + im * im) / tail.length ** 2;
    };
    const tones = goertzel(3100 * 1.25) + goertzel(4700 * 1.25);
    // A clean shift keeps all of it (amplitudes 0.15 and 0.1 give 0.15^2/4 + 0.1^2/4). Matching on the raw
    // signal kept under 1 % of it, with the highs matched as well it is around a third.
    expect(tones).toBeGreaterThan(0.15 * (0.15 ** 2 / 4 + 0.1 ** 2 / 4));
  });

  it("outputs silence for silence and never NaN", () => {
    const output = shift(new Float32Array(SAMPLE_RATE), 2);
    expect(output.every((value) => value === 0)).toBe(true);
  });

  it("clamps ratios that are out of range", () => {
    const shifter = new WsolaPitchShifter(SAMPLE_RATE, 1);
    shifter.setRatio(100);
    shifter.setRatio(Number.NaN);
    const output = new Float32Array(QUANTUM);
    for (let i = 0; i < 400; i++) shifter.process([sine(440, 0.01).subarray(0, QUANTUM)], [output], QUANTUM);
    expect(output.every(Number.isFinite)).toBe(true);
    expect(MIN_PITCH_RATIO).toBeLessThanOrEqual(0.3 / 3 + 1e-9);
    expect(MAX_PITCH_RATIO).toBeGreaterThanOrEqual(3 / 0.25);
  });

  it("starts over after a reset", () => {
    const shifter = new WsolaPitchShifter(SAMPLE_RATE, 1);
    shifter.setRatio(1.5);
    const chunk = new Float32Array(QUANTUM);
    const input = sine(440, 0.2);
    for (let start = 0; start + QUANTUM <= input.length; start += QUANTUM) {
      shifter.process([input.subarray(start, start + QUANTUM)], [chunk], QUANTUM);
    }
    shifter.reset();
    shifter.process([input.subarray(0, QUANTUM)], [chunk], QUANTUM);
    expect(chunk.every((value) => value === 0)).toBe(true);
  });
});
