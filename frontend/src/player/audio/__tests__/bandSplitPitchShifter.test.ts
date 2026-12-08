import { describe, expect, it } from "vitest";
import { BandSplitPitchShifter } from "../bandSplitPitchShifter.ts";
import { createPitchShifterDsp, MUSIC_SHIFTER, VIDEO_SHIFTER } from "../pitchShifterProfile.ts";
import { WsolaPitchShifter } from "../wsolaPitchShifter.ts";

const SAMPLE_RATE = 48000;
const QUANTUM = 128;

function tones(parts: [number, number][], seconds: number): Float32Array {
  const samples = new Float32Array(Math.round(seconds * SAMPLE_RATE));
  for (const [frequency, amplitude] of parts) {
    for (let i = 0; i < samples.length; i++) {
      samples[i] = (samples[i] ?? 0) + amplitude * Math.sin((2 * Math.PI * frequency * i) / SAMPLE_RATE);
    }
  }
  return samples;
}

function run(shifter: BandSplitPitchShifter, input: Float32Array, channels = 1): Float32Array {
  const output = new Float32Array(input.length);
  for (let start = 0; start < input.length; start += QUANTUM) {
    const length = Math.min(QUANTUM, input.length - start);
    const chunk = input.subarray(start, start + length);
    const out = Array.from({ length: channels }, () => new Float32Array(length));
    shifter.process(Array.from({ length: channels }, () => chunk), out, length);
    output.set(out[0] ?? new Float32Array(length), start);
  }
  return output;
}

/** Share of the power of `samples` at `frequency`, as the amplitude of the sine that fits best */
function amplitudeAt(samples: Float32Array, frequency: number): number {
  let re = 0;
  let im = 0;
  for (let i = 0; i < samples.length; i++) {
    re += (samples[i] ?? 0) * Math.cos((2 * Math.PI * frequency * i) / SAMPLE_RATE);
    im += (samples[i] ?? 0) * Math.sin((2 * Math.PI * frequency * i) / SAMPLE_RATE);
  }
  return (2 * Math.hypot(re, im)) / samples.length;
}

const BANDS = MUSIC_SHIFTER.bands;

describe(BandSplitPitchShifter, () => {
  it("has bands in the music and in the video profile, and the video one delays less", () => {
    expect(BANDS).toBeDefined();
    expect(VIDEO_SHIFTER.bands).toBeDefined();
    const music = createPitchShifterDsp(SAMPLE_RATE, 2, MUSIC_SHIFTER);
    const video = createPitchShifterDsp(SAMPLE_RATE, 2, VIDEO_SHIFTER);
    expect(music).toBeInstanceOf(BandSplitPitchShifter);
    expect(video).toBeInstanceOf(BandSplitPitchShifter);
    if (!(music instanceof BandSplitPitchShifter) || !(video instanceof BandSplitPitchShifter)) return;
    // Lip-sync: audio is found late from about 125 ms
    expect(video.latencySamples / SAMPLE_RATE).toBeLessThan(0.14);
    expect(video.latencySamples).toBeLessThan(music.latencySamples);
  });

  it("builds a single shifter for a profile without bands", () => {
    expect(createPitchShifterDsp(SAMPLE_RATE, 2, { single: { hopSeconds: 0.02, seekSeconds: 0.01 } })).toBeInstanceOf(WsolaPitchShifter);
  });

  it.each([0.5, 0.8, 1.25])("moves a bass tone and a high tone together by a ratio of %s", (ratio) => {
    if (!BANDS) throw new Error("no bands");
    const shifter = new BandSplitPitchShifter(SAMPLE_RATE, 1, BANDS);
    shifter.setRatio(ratio);
    const output = run(shifter, tones([[70, 0.3], [1000, 0.3]], 4));
    const tail = output.subarray(2 * SAMPLE_RATE, 3 * SAMPLE_RATE);
    // Both come out at their shifted frequency, at the level they went in with
    expect(amplitudeAt(tail, 70 * ratio)).toBeGreaterThan(0.18);
    expect(amplitudeAt(tail, 1000 * ratio)).toBeGreaterThan(0.18);
    // ... and not at the place the other band would have left them
    expect(amplitudeAt(tail, 70)).toBeLessThan(0.05);
  });

  it("lines up the bands, so a click is one click", () => {
    if (!BANDS) throw new Error("no bands");
    // A click holds the bass and the highs at once. If the bands came out at different times it would be heard twice
    const input = new Float32Array(4 * SAMPLE_RATE);
    for (const time of [1.5, 2.6]) {
      const start = Math.round(time * SAMPLE_RATE);
      for (let i = 0; i < 0.02 * SAMPLE_RATE; i++) input[start + i] = 0.6 * Math.exp(-i / (0.003 * SAMPLE_RATE)) * (1 + (i % 2 === 0 ? 0.8 : -0.8));
    }
    const shifter = new BandSplitPitchShifter(SAMPLE_RATE, 1, BANDS);
    shifter.setRatio(1);
    const output = run(shifter, input);
    const found: number[] = [];
    let quiet = 0;
    let inside = false;
    for (let i = 0; i < output.length; i++) {
      const value = Math.abs(output[i] ?? 0);
      if (!inside && value > 0.1) {
        inside = true;
        quiet = 0;
        found.push(i / SAMPLE_RATE);
      } else if (inside) {
        quiet = value < 0.02 ? quiet + 1 : 0;
        if (quiet > 0.02 * SAMPLE_RATE) inside = false;
      }
    }
    expect(found).toHaveLength(2);
    expect((found[1] ?? 0) - (found[0] ?? 0)).toBeCloseTo(1.1, 2);
  });

  it("is silent for silence and stays finite", () => {
    if (!BANDS) throw new Error("no bands");
    const shifter = new BandSplitPitchShifter(SAMPLE_RATE, 2, BANDS);
    shifter.setRatio(1.3);
    const output = run(shifter, new Float32Array(SAMPLE_RATE), 2);
    expect(output.every((value) => value === 0)).toBe(true);
  });

  it("starts over after a reset", () => {
    if (!BANDS) throw new Error("no bands");
    const shifter = new BandSplitPitchShifter(SAMPLE_RATE, 1, BANDS);
    shifter.setRatio(0.9);
    run(shifter, tones([[200, 0.3]], 1));
    shifter.reset();
    const output = run(shifter, tones([[200, 0.3]], 2));
    expect(amplitudeAt(output.subarray(SAMPLE_RATE), 200 * 0.9)).toBeGreaterThan(0.2);
  });
});
