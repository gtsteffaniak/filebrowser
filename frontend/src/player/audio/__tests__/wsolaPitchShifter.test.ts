import { describe, expect, it } from "vitest";
import { MAX_PITCH_RATIO, MIN_PITCH_RATIO, MUSIC_PROFILE, VIDEO_PROFILE, WsolaPitchShifter } from "../wsolaPitchShifter.ts";

const SAMPLE_RATE = 48000;
const QUANTUM = 128;

function sine(frequency: number, seconds: number): Float32Array {
  const samples = new Float32Array(Math.round(seconds * SAMPLE_RATE));
  for (let i = 0; i < samples.length; i++) samples[i] = 0.5 * Math.sin((2 * Math.PI * frequency * i) / SAMPLE_RATE);
  return samples;
}

function shift(
  input: Float32Array,
  ratio: number,
  profile = MUSIC_PROFILE,
  beforeQuantum?: (shifter: WsolaPitchShifter, start: number) => void,
): Float32Array {
  const shifter = new WsolaPitchShifter(SAMPLE_RATE, 1, profile);
  shifter.setRatio(ratio);
  const output = new Float32Array(input.length);
  for (let start = 0; start < input.length; start += QUANTUM) {
    beforeQuantum?.(shifter, start);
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
    const window = SAMPLE_RATE / 20;
    for (let start = 0; start + window <= output.length; start += window) {
      let energy = 0;
      for (const value of output.subarray(start, start + window)) energy += value * value;
      expect(Math.sqrt(energy / window)).toBeGreaterThan(0.1);
    }
  });

  it("keeps the level of the signal", () => {
    const output = shift(sine(440, 2), 1.5).subarray(SAMPLE_RATE);
    const peak = output.reduce((max, value) => Math.max(max, Math.abs(value)), 0);
    expect(peak).toBeGreaterThan(0.45);
    expect(peak).toBeLessThan(0.58);
  });

  it("keeps the high frequencies of a signal that is dominated by bass", () => {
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
    expect(tones).toBeGreaterThan(0.15 * (0.15 ** 2 / 4 + 0.1 ** 2 / 4));
  });

  it("outputs silence for silence and never NaN", () => {
    const output = shift(new Float32Array(SAMPLE_RATE), 2);
    expect(output.every((value) => value === 0)).toBe(true);
  });

  it("clamps ratios that are out of range", () => {
    const input = sine(440, 1);
    let updated = false;
    const clamped = shift(input, 100, MUSIC_PROFILE, (shifter, start) => {
      if (updated || start < SAMPLE_RATE / 2) return;
      updated = true;
      shifter.setRatio(Number.NaN);
    });
    expect(updated).toBe(true);
    expect(clamped).toEqual(shift(input, MAX_PITCH_RATIO));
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

  describe("hits", () => {
    const HIT_TIMES = [0.5, 0.93, 1.41, 1.8, 2.33, 2.74, 3.2];
    const SECONDS = 3.8;

    /** A quiet chord with short noise bursts at irregular times, so they land at every phase of the grains */
    function drums(): Float32Array {
      const samples = new Float32Array(Math.round(SECONDS * SAMPLE_RATE));
      for (let i = 0; i < samples.length; i++) {
        const t = i / SAMPLE_RATE;
        samples[i] = 0.05 * Math.sin(2 * Math.PI * 110 * t) + 0.05 * Math.sin(2 * Math.PI * 220 * t) + 0.04 * Math.sin(2 * Math.PI * 277.2 * t);
      }
      let seed = 4242;
      for (const time of HIT_TIMES) {
        const start = Math.round(time * SAMPLE_RATE);
        for (let i = 0; i < 0.03 * SAMPLE_RATE; i++) {
          seed = (seed * 1664525 + 1013904223) >>> 0;
          samples[start + i] = (samples[start + i] ?? 0) + (seed / 4294967296 - 0.5) * 1.6 * Math.exp(-i / (0.004 * SAMPLE_RATE));
        }
      }
      return samples;
    }

    /** Start times (s) of the bursts in the signal, the level crosses 30 % of the biggest, and stays under 10 % of it for 3 ms before the next one counts */
    function bursts(samples: Float32Array): number[] {
      const window = Math.round(0.0015 * SAMPLE_RATE);
      const quiet = Math.round(0.003 * SAMPLE_RATE);
      const level = new Float32Array(samples.length);
      let peak = 0;
      for (let i = 0; i < samples.length; i++) {
        let max = 0;
        for (let j = Math.max(0, i - window); j <= i; j++) max = Math.max(max, Math.abs(samples[j] ?? 0));
        level[i] = max;
        peak = Math.max(peak, max);
      }
      const starts: number[] = [];
      let inside = false;
      let quietFor = 0;
      for (let i = 0; i < level.length; i++) {
        const value = level[i] ?? 0;
        if (!inside && value > 0.3 * peak) {
          inside = true;
          quietFor = 0;
          starts.push(i / SAMPLE_RATE);
        } else if (inside) {
          quietFor = value < 0.1 * peak ? quietFor + 1 : 0;
          if (quietFor >= quiet) inside = false;
        }
      }
      return starts;
    }

    it.each([0.5, 0.8, 1.25, 2])("plays each hit once and on time at a ratio of %s", (ratio) => {
      const found = bursts(shift(drums(), ratio));
      expect(found).toHaveLength(HIT_TIMES.length);
      const offsets = found.map((time, index) => time - (HIT_TIMES[index] ?? 0));
      const middle = [...offsets].sort((a, b) => a - b)[Math.floor(offsets.length / 2)] ?? 0;
      for (const offset of offsets) expect(Math.abs(offset - middle)).toBeLessThan(0.006);
    });

    it("does not need the hit handling at a ratio of 1", () => {
      const found = bursts(shift(drums(), 1));
      expect(found).toHaveLength(HIT_TIMES.length);
    });
  });

  it("does not move audio away from its place when many splices match as well", () => {
    const input = new Float32Array(SAMPLE_RATE * 3);
    for (let i = 0; i < input.length; i++) input[i] = 0.5 * Math.sin((2 * Math.PI * 60 * i) / SAMPLE_RATE);
    const start = Math.round(1.7 * SAMPLE_RATE);
    for (let i = 0; i < 0.2 * SAMPLE_RATE; i++) input[start + i] = (input[start + i] ?? 0) + 0.5 * Math.exp(-i / (0.03 * SAMPLE_RATE));
    const output = shift(input, 1, { hopSeconds: 0.05, seekSeconds: 0.025, preEmphasis: 0, searchStrides: [16, 4, 1], transients: false });
    // The output is the input delayed by about the latency, which a splice in a periodic tone cannot tell apart
    // from a few periods more or less, so look for the delay that fits best around it
    const nominal = Math.round(0.175 * SAMPLE_RATE);
    let bestError = Number.POSITIVE_INFINITY;
    for (let delay = nominal - 300; delay <= nominal + 300; delay += 2) {
      let difference = 0;
      let energy = 0;
      for (let i = start - 4000; i < start + 12000; i += 2) {
        difference += ((output[i + delay] ?? 0) - (input[i] ?? 0)) ** 2;
        energy += (input[i] ?? 0) ** 2;
      }
      bestError = Math.min(bestError, difference / energy);
    }
    expect(bestError).toBeLessThan(0.05);
  });
});
