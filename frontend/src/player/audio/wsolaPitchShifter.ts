/**
 * Streaming pitch shifter that keeps the duration: waveform-similarity overlap-add (WSOLA) time
 * stretching by the ratio, followed by resampling at the ratio. Every splice point is chosen by
 * cross-correlation, so the two overlapping grains are in phase and there is no echo or doubling.
 *
 * Plain DSP with no Web Audio types: `pitchShifterProcessor.ts` runs it inside an AudioWorklet and the
 * unit tests run it directly.
 */

/** The ratio is the pitch divided by the playback rate, so it reaches 0.3 / 3 and 3 / 0.25 at the slider extremes */
export const MIN_PITCH_RATIO = 0.1;
export const MAX_PITCH_RATIO = 12;

export interface WsolaProfile {
  /** Distance between two grains. Each grain is twice as long and overlaps its neighbours by half. */
  hopSeconds: number;
  /** How far from its nominal position a grain may move to find the best splice */
  seekSeconds: number;
}

/**
 * Long grains: a splice has to span the period of the lowest notes (a 50 Hz bass is 20 ms) to find a
 * matching phase, and music has no single pitch to lock on, so it needs more context than speech.
 * The cost is smeared drum hits and a delay of about hop + seek + frame (~105 ms at these values).
 */
export const MUSIC_PROFILE: WsolaProfile = { hopSeconds: 0.03, seekSeconds: 0.015 };
/** Shorter grains for video, where the audio delay shows as lip-sync offset (~70 ms at these values) */
export const VIDEO_PROFILE: WsolaProfile = { hopSeconds: 0.02, seekSeconds: 0.01 };

/** The coarse search compares every Nth sample, then refines around the best match */
const COARSE_STRIDE = 4;
const INPUT_RING_SIZE = 1 << 16;
const STRETCH_RING_SIZE = 1 << 15;
/** Output samples per render quantum the stretched buffer must be able to cover */
const QUANTUM_MARGIN = 128;
/** Cutoff of the anti-aliasing filter used when the pitch goes up, as a share of the sample rate */
const ANTI_ALIAS_CUTOFF = 0.45;
/**
 * Splices are judged on a pre-emphasised copy of the input (x[n] - a * x[n-1]). Music is dominated by
 * its bass, so on the raw signal the splice lines up the bass and leaves the highs out of phase, which
 * is heard as comb filtering: a dull, hollow sound. Emphasising the highs makes them count as well.
 * Measured on synthetic mixes: 0 smears the highs, 0.9 and above start to smear the bass instead, 0.5 to 0.85 keep both.
 */
const PRE_EMPHASIS = 0.7;

/** Resampler: windowed sinc, flat to ~0.39 of the sample rate (18 kHz at 48 kHz) */
const SINC_HALF = 16;
const SINC_TAPS = SINC_HALF * 2;
const SINC_PHASES = 512;
const SINC_CUTOFF = 0.44;
const KAISER_BETA = 6;

/** Fourth order Butterworth low-pass: two biquads with these Q values */
const BUTTERWORTH_Q = [0.5411961, 1.3065630] as const;

class Biquad {
  private b0 = 1;
  private b1 = 0;
  private b2 = 0;
  private a1 = 0;
  private a2 = 0;
  private x1: number[];
  private x2: number[];
  private y1: number[];
  private y2: number[];

  constructor(channels: number) {
    this.x1 = new Array<number>(channels).fill(0);
    this.x2 = new Array<number>(channels).fill(0);
    this.y1 = new Array<number>(channels).fill(0);
    this.y2 = new Array<number>(channels).fill(0);
  }

  setLowpass(cutoff: number, q: number, sampleRate: number): void {
    const w0 = (2 * Math.PI * cutoff) / sampleRate;
    const cos = Math.cos(w0);
    const alpha = Math.sin(w0) / (2 * q);
    const a0 = 1 + alpha;
    this.b0 = (1 - cos) / 2 / a0;
    this.b1 = (1 - cos) / a0;
    this.b2 = this.b0;
    this.a1 = (-2 * cos) / a0;
    this.a2 = (1 - alpha) / a0;
  }

  reset(): void {
    this.x1.fill(0);
    this.x2.fill(0);
    this.y1.fill(0);
    this.y2.fill(0);
  }

  process(channel: number, x: number): number {
    const y =
      this.b0 * x +
      this.b1 * (this.x1[channel] ?? 0) +
      this.b2 * (this.x2[channel] ?? 0) -
      this.a1 * (this.y1[channel] ?? 0) -
      this.a2 * (this.y2[channel] ?? 0);
    this.x2[channel] = this.x1[channel] ?? 0;
    this.x1[channel] = x;
    this.y2[channel] = this.y1[channel] ?? 0;
    this.y1[channel] = y;
    return y;
  }
}

function besselI0(x: number): number {
  let sum = 1;
  let term = 1;
  for (let k = 1; k < 40; k++) {
    term *= (x / (2 * k)) ** 2;
    sum += term;
  }
  return sum;
}

let sincTable: Float32Array | null = null;

/** One row of `SINC_TAPS` coefficients per fractional position, each row sums to 1 */
function getSincTable(): Float32Array {
  if (sincTable) return sincTable;
  const table = new Float32Array((SINC_PHASES + 1) * SINC_TAPS);
  const norm = besselI0(KAISER_BETA);
  for (let phase = 0; phase <= SINC_PHASES; phase++) {
    const fraction = phase / SINC_PHASES;
    let sum = 0;
    for (let k = 0; k < SINC_TAPS; k++) {
      const distance = k - (SINC_HALF - 1) - fraction;
      const x = Math.PI * SINC_CUTOFF * 2 * distance;
      const sinc = Math.abs(x) < 1e-9 ? 1 : Math.sin(x) / x;
      const position = distance / SINC_HALF;
      const kaiser = Math.abs(position) >= 1 ? 0 : besselI0(KAISER_BETA * Math.sqrt(1 - position * position)) / norm;
      const value = sinc * kaiser;
      table[phase * SINC_TAPS + k] = value;
      sum += value;
    }
    for (let k = 0; k < SINC_TAPS; k++) table[phase * SINC_TAPS + k] = (table[phase * SINC_TAPS + k] ?? 0) / sum;
  }
  sincTable = table;
  return table;
}

export class WsolaPitchShifter {
  private readonly channels: number;
  private readonly sampleRate: number;
  private readonly hop: number;
  private readonly frame: number;
  private readonly seek: number;
  private readonly window: Float32Array;
  private readonly sinc: Float32Array;
  private readonly inputRing: Float32Array[];
  /** The pre-emphasised input the splices are judged on, one ring per channel */
  private readonly matchRing: Float32Array[];
  private readonly lastSample: Float32Array;
  private readonly stretchRing: Float32Array[];
  private readonly filters: Biquad[];

  private ratio = 1;
  private filtering = false;
  /** Input samples received so far */
  private written = 0;
  /** Grains placed so far */
  private grains = 0;
  /** Where the next grain nominally starts in the input */
  private ideal = 0;
  /** Where the previous grain really started in the input, -1 before the first one */
  private previousSource = -1;
  /** Stretched samples that no later grain will change */
  private finalEnd = 0;
  private readPosition = 0;
  private primed = false;

  constructor(sampleRate: number, channels = 2, profile: WsolaProfile = MUSIC_PROFILE) {
    this.sampleRate = sampleRate;
    this.channels = Math.max(1, channels);
    this.hop = Math.max(32, Math.round(sampleRate * profile.hopSeconds));
    this.frame = this.hop * 2;
    this.seek = Math.max(8, Math.round(sampleRate * profile.seekSeconds));
    this.window = new Float32Array(this.frame);
    for (let i = 0; i < this.frame; i++) this.window[i] = 0.5 - 0.5 * Math.cos((2 * Math.PI * i) / this.frame);
    this.sinc = getSincTable();
    this.inputRing = Array.from({ length: this.channels }, () => new Float32Array(INPUT_RING_SIZE));
    this.matchRing = Array.from({ length: this.channels }, () => new Float32Array(INPUT_RING_SIZE));
    this.lastSample = new Float32Array(this.channels);
    this.stretchRing = Array.from({ length: this.channels }, () => new Float32Array(STRETCH_RING_SIZE));
    this.filters = BUTTERWORTH_Q.map(() => new Biquad(this.channels));
  }

  /** Frequency ratio: 1 keeps the pitch, 2 is an octave up, 0.5 an octave down */
  setRatio(ratio: number): void {
    if (!Number.isFinite(ratio)) return;
    const next = Math.min(MAX_PITCH_RATIO, Math.max(MIN_PITCH_RATIO, ratio));
    if (next === this.ratio) return;
    this.ratio = next;
    this.filtering = next > 1;
    if (!this.filtering) return;
    const cutoff = (ANTI_ALIAS_CUTOFF * this.sampleRate) / next;
    for (const [index, filter] of this.filters.entries()) {
      filter.setLowpass(cutoff, BUTTERWORTH_Q[index] ?? Math.SQRT1_2, this.sampleRate);
    }
  }

  /** Forgets all audio, for when the stream was not fed for a while */
  reset(): void {
    for (const ring of this.inputRing) ring.fill(0);
    for (const ring of this.matchRing) ring.fill(0);
    for (const ring of this.stretchRing) ring.fill(0);
    this.lastSample.fill(0);
    for (const filter of this.filters) filter.reset();
    this.written = 0;
    this.grains = 0;
    this.ideal = 0;
    this.previousSource = -1;
    this.finalEnd = 0;
    this.readPosition = 0;
    this.primed = false;
  }

  /** Samples between an input sample and the same sample at the output, once playing */
  get latencySamples(): number {
    return this.hop + this.seek + this.frame;
  }

  /** Processes `length` samples. A missing input channel repeats the first one, a missing input is silence. */
  process(input: ArrayLike<Float32Array>, output: ArrayLike<Float32Array>, length: number): void {
    this.pushInput(input, length);
    this.placeGrains();
    this.render(output, length);
  }

  private pushInput(input: ArrayLike<Float32Array>, length: number): void {
    const mask = INPUT_RING_SIZE - 1;
    for (let ch = 0; ch < this.channels; ch++) {
      const source = input[ch] ?? input[0];
      const ring = this.inputRing[ch];
      const match = this.matchRing[ch];
      if (!ring || !match) continue;
      let previous = this.lastSample[ch] ?? 0;
      for (let i = 0; i < length; i++) {
        let sample = source?.[i] ?? 0;
        if (this.filtering) {
          for (const filter of this.filters) sample = filter.process(ch, sample);
        }
        const position = (this.written + i) & mask;
        ring[position] = sample;
        match[position] = sample - PRE_EMPHASIS * previous;
        previous = sample;
      }
      this.lastSample[ch] = previous;
    }
    this.written += length;
  }

  private placeGrains(): void {
    for (;;) {
      const ideal = Math.round(this.ideal);
      const lookahead = this.previousSource < 0 ? 0 : this.seek;
      if (this.written < ideal + lookahead + this.frame) return;
      const source = this.findSource(ideal);
      this.overlapAdd(source);
      this.previousSource = source;
      this.ideal += this.hop / this.ratio;
    }
  }

  /** The start near `ideal` whose first half best continues the samples that followed the previous grain */
  private findSource(ideal: number): number {
    if (this.previousSource < 0) return ideal;
    const template = this.previousSource + this.hop;
    const oldest = this.written - INPUT_RING_SIZE + 1;
    const lo = Math.max(ideal - this.seek, 0, oldest);
    const hi = Math.min(ideal + this.seek, this.written - this.frame);
    if (hi < lo || template < oldest) return Math.max(0, Math.min(ideal, this.written - this.frame));

    let best = Math.min(hi, Math.max(lo, ideal));
    let bestScore = this.similarity(best, template, 1);
    let coarseBest = best;
    let coarseScore = this.similarity(best, template, COARSE_STRIDE);
    for (let candidate = lo; candidate <= hi; candidate += COARSE_STRIDE) {
      const score = this.similarity(candidate, template, COARSE_STRIDE);
      if (score > coarseScore) {
        coarseScore = score;
        coarseBest = candidate;
      }
    }
    const from = Math.max(lo, coarseBest - COARSE_STRIDE + 1);
    const to = Math.min(hi, coarseBest + COARSE_STRIDE - 1);
    for (let candidate = from; candidate <= to; candidate++) {
      const score = this.similarity(candidate, template, 1);
      if (score > bestScore) {
        bestScore = score;
        best = candidate;
      }
    }
    return best;
  }

  /** Normalised cross-correlation of the overlap region at `candidate` with the template, over all channels */
  private similarity(candidate: number, template: number, stride: number): number {
    const mask = INPUT_RING_SIZE - 1;
    let cross = 0;
    let energy = 0;
    for (const ring of this.matchRing) {
      for (let i = 0; i < this.hop; i += stride) {
        const a = ring[(candidate + i) & mask] ?? 0;
        cross += a * (ring[(template + i) & mask] ?? 0);
        energy += a * a;
      }
    }
    return cross / Math.sqrt(energy + 1e-9);
  }

  private overlapAdd(source: number): void {
    const inMask = INPUT_RING_SIZE - 1;
    const outMask = STRETCH_RING_SIZE - 1;
    const outPosition = this.grains * this.hop;
    for (let ch = 0; ch < this.channels; ch++) {
      const input = this.inputRing[ch];
      const stretched = this.stretchRing[ch];
      if (!input || !stretched) continue;
      for (let i = 0; i < this.hop; i++) {
        const index = (outPosition + i) & outMask;
        stretched[index] = (stretched[index] ?? 0) + (this.window[i] ?? 0) * (input[(source + i) & inMask] ?? 0);
      }
      for (let i = this.hop; i < this.frame; i++) {
        stretched[(outPosition + i) & outMask] = (this.window[i] ?? 0) * (input[(source + i) & inMask] ?? 0);
      }
    }
    this.grains++;
    this.finalEnd = this.grains * this.hop;
  }

  private render(output: ArrayLike<Float32Array>, length: number): void {
    const mask = STRETCH_RING_SIZE - 1;
    const prime = this.hop + Math.ceil(QUANTUM_MARGIN * Math.max(1, this.ratio)) + SINC_TAPS;
    const channels = Array.from(output);
    for (let n = 0; n < length; n++) {
      if (!this.primed && this.finalEnd - this.readPosition >= prime) this.primed = true;
      const index = Math.floor(this.readPosition);
      if (!this.primed || index + SINC_HALF >= this.finalEnd) {
        this.primed = false;
        for (const out of channels) out[n] = 0;
        continue;
      }
      const row = Math.round((this.readPosition - index) * SINC_PHASES) * SINC_TAPS;
      const first = index - (SINC_HALF - 1);
      for (const [ch, out] of channels.entries()) {
        const stretched = this.stretchRing[Math.min(ch, this.channels - 1)];
        if (!stretched) continue;
        let sum = 0;
        for (let k = 0; k < SINC_TAPS; k++) sum += (this.sinc[row + k] ?? 0) * (stretched[(first + k) & mask] ?? 0);
        out[n] = sum;
      }
      this.readPosition += this.ratio;
    }
  }
}
