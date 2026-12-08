/**
 * Pitch shifter that runs the bass and the rest of the sound through separate WSOLA shifters.
 * A single WSOLA has to pick one grain length.
 * Plain DSP with no Web Audio types, like `wsolaPitchShifter.ts`.
 */

import { Biquad, WsolaPitchShifter, type WsolaProfile } from "./wsolaPitchShifter.ts";

export interface BandSplitProfile {
  /** Where the sound is split, in Hz */
  crossoverHz: number;
  /** Grains for everything below the crossover */
  low: WsolaProfile;
  /** Grains for everything above it */
  high: WsolaProfile;
}

/** The delay between the bands can be a good part of a second at the lowest ratios */
const DELAY_RING_SIZE = 1 << 17;
/** Two cascaded 2nd order Butterworth filters make a Linkwitz-Riley 4th order crossover: the bands add up flat */
const BUTTERWORTH_Q = Math.SQRT1_2;
/** Most a band delay moves per output sample, so a correction bends the pitch of that band by only a few percent */
const DELAY_SLEW = 1 / 32;

export class BandSplitPitchShifter {
  private readonly channels: number;
  private readonly low: WsolaPitchShifter;
  private readonly high: WsolaPitchShifter;
  private readonly lowFilters: Biquad[];
  private readonly highFilters: Biquad[];
  private readonly lowIn: Float32Array[];
  private readonly highIn: Float32Array[];
  private readonly lowOut: Float32Array[];
  private readonly highOut: Float32Array[];
  private readonly lowRing: Float32Array[];
  private readonly highRing: Float32Array[];
  private scratchLength = 0;
  /** Output samples produced, the clock the delays are counted on */
  private count = 0;
  /** How far each band is delayed, -1 until both have started */
  private lowDelay = -1;
  private highDelay = -1;
  private lowTarget = 0;
  private highTarget = 0;
  /** Input position difference between the bands that goes with the startup delays */
  private alignOffset = Number.NaN;
  private lowPrimes = 0;
  private highPrimes = 0;
  private realign = false;

  constructor(sampleRate: number, channels: number, profile: BandSplitProfile) {
    this.channels = Math.max(1, channels);
    this.low = new WsolaPitchShifter(sampleRate, this.channels, profile.low);
    this.high = new WsolaPitchShifter(sampleRate, this.channels, profile.high);
    this.lowFilters = [new Biquad(this.channels), new Biquad(this.channels)];
    this.highFilters = [new Biquad(this.channels), new Biquad(this.channels)];
    for (const filter of this.lowFilters) filter.setLowpass(profile.crossoverHz, BUTTERWORTH_Q, sampleRate);
    for (const filter of this.highFilters) filter.setHighpass(profile.crossoverHz, BUTTERWORTH_Q, sampleRate);
    const make = () => Array.from({ length: this.channels }, () => new Float32Array(0));
    this.lowIn = make();
    this.highIn = make();
    this.lowOut = make();
    this.highOut = make();
    const ring = () => Array.from({ length: this.channels }, () => new Float32Array(DELAY_RING_SIZE));
    this.lowRing = ring();
    this.highRing = ring();
  }

  setRatio(ratio: number): void {
    this.low.setRatio(ratio);
    this.high.setRatio(ratio);
  }

  reset(): void {
    this.low.reset();
    this.high.reset();
    for (const filter of [...this.lowFilters, ...this.highFilters]) filter.reset();
    for (const ring of [...this.lowRing, ...this.highRing]) ring.fill(0);
    this.count = 0;
    this.lowDelay = -1;
    this.highDelay = -1;
    this.lowTarget = 0;
    this.highTarget = 0;
    this.alignOffset = Number.NaN;
    this.lowPrimes = 0;
    this.highPrimes = 0;
    this.realign = false;
  }

  /** Samples between an input sample and the same sample at the output once playing */
  get latencySamples(): number {
    return Math.max(this.low.latencySamples, this.high.latencySamples);
  }

  process(input: ArrayLike<Float32Array>, output: ArrayLike<Float32Array>, length: number): void {
    this.ensureScratch(length);
    for (let ch = 0; ch < this.channels; ch++) {
      const source = input[ch] ?? input[0];
      const lowIn = this.lowIn[ch];
      const highIn = this.highIn[ch];
      if (!lowIn || !highIn) continue;
      for (let i = 0; i < length; i++) {
        const sample = source?.[i] ?? 0;
        let low = sample;
        let high = sample;
        for (const filter of this.lowFilters) low = filter.process(ch, low);
        for (const filter of this.highFilters) high = filter.process(ch, high);
        lowIn[i] = low;
        highIn[i] = high;
      }
    }
    this.low.process(this.lowIn, this.lowOut, length);
    this.high.process(this.highIn, this.highOut, length);

    // A band that started over has shifted against the other one, so its delay is moved to the new alignment at once
    if ((this.lowPrimes > 0 && this.low.primeCount > this.lowPrimes) || (this.highPrimes > 0 && this.high.primeCount > this.highPrimes)) {
      this.realign = true;
    }
    this.lowPrimes = this.low.primeCount;
    this.highPrimes = this.high.primeCount;
    if (this.lowDelay < 0 && this.low.startLatency >= 0 && this.high.startLatency >= 0) {
      const difference = this.low.startLatency - this.high.startLatency;
      this.lowDelay = Math.min(DELAY_RING_SIZE - 1, Math.max(0, -difference));
      this.highDelay = Math.min(DELAY_RING_SIZE - 1, Math.max(0, difference));
      this.lowTarget = this.lowDelay;
      this.highTarget = this.highDelay;
    } else if (this.lowDelay >= 0) {
      if (this.retarget() && this.realign) {
        this.lowDelay = this.lowTarget;
        this.highDelay = this.highTarget;
        this.realign = false;
      }
    }
    this.mix(output, length);
    this.count += length;
  }

  private retarget(): boolean {
    const low = this.low.outputInputPosition;
    const high = this.high.outputInputPosition;
    if (low < 0 || high < 0) return false;
    if (Number.isNaN(this.alignOffset)) this.alignOffset = low - high - (this.lowDelay - this.highDelay);
    const difference = low - high - this.alignOffset;
    this.lowTarget = Math.min(DELAY_RING_SIZE - 2, Math.max(0, difference));
    this.highTarget = Math.min(DELAY_RING_SIZE - 2, Math.max(0, -difference));
    return true;
  }

  private ensureScratch(length: number): void {
    if (length <= this.scratchLength) return;
    this.scratchLength = length;
    for (const set of [this.lowIn, this.highIn, this.lowOut, this.highOut]) {
      for (let ch = 0; ch < this.channels; ch++) set[ch] = new Float32Array(length);
    }
  }

  /** Adds the bands, each read back from its ring by its own delay */
  private mix(output: ArrayLike<Float32Array>, length: number): void {
    const mask = DELAY_RING_SIZE - 1;
    const ready = this.lowDelay >= 0;
    let lowDelay = this.lowDelay;
    let highDelay = this.highDelay;
    for (let ch = 0; ch < this.channels; ch++) {
      const out = output[ch];
      const lowRing = this.lowRing[ch];
      const highRing = this.highRing[ch];
      const lowOut = this.lowOut[ch];
      const highOut = this.highOut[ch];
      if (!out || !lowRing || !highRing || !lowOut || !highOut) continue;
      lowDelay = this.lowDelay;
      highDelay = this.highDelay;
      for (let i = 0; i < length; i++) {
        const position = (this.count + i) & mask;
        lowRing[position] = lowOut[i] ?? 0;
        highRing[position] = highOut[i] ?? 0;
        if (!ready) {
          out[i] = 0;
          continue;
        }
        lowDelay += Math.max(-DELAY_SLEW, Math.min(DELAY_SLEW, this.lowTarget - lowDelay));
        highDelay += Math.max(-DELAY_SLEW, Math.min(DELAY_SLEW, this.highTarget - highDelay));
        out[i] = readDelayed(lowRing, this.count + i, lowDelay) + readDelayed(highRing, this.count + i, highDelay);
      }
    }
    if (ready) {
      this.lowDelay = lowDelay;
      this.highDelay = highDelay;
    }
  }
}

function readDelayed(ring: Float32Array, position: number, delay: number): number {
  const whole = Math.floor(delay);
  const fraction = delay - whole;
  const mask = DELAY_RING_SIZE - 1;
  const newer = ring[(position - whole) & mask] ?? 0;
  if (fraction === 0) return newer;
  return newer + ((ring[(position - whole - 1) & mask] ?? 0) - newer) * fraction;
}
