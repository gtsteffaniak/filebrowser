/**
 * Streaming pitch shifter: waveform-similarity overlap-add (WSOLA) time
 * stretching by the ratio followed by resampling at the ratio. Every splice point is chosen by
 * cross-correlation, so the two overlapping grains are in phase.
 *
 * Plain DSP with no Web Audio types `pitchShifterProcessor.ts` runs inside an AudioWorklet
 */

/** The ratio is the pitch divided by the playback rate */
export const MIN_PITCH_RATIO = 0.1;
export const MAX_PITCH_RATIO = 12;

export interface WsolaProfile {
  /** Distance between two grains */
  hopSeconds: number;
  /** How far from its nominal position a grain may move to find the best splice */
  seekSeconds: number;
  /** Pre-emphasis of the signal the splices are judged on */
  preEmphasis?: number;
  /** Keep drum hits and other onsets intact, on by default */
  transients?: boolean;
  /** Steps of the splice search, from coarse to fine, each refined within the one before. Ends in 1. Default `[4, 1]` */
  searchStrides?: number[];
}

export const MUSIC_PROFILE: WsolaProfile = { hopSeconds: 0.03, seekSeconds: 0.015 };
export const VIDEO_PROFILE: WsolaProfile = { hopSeconds: 0.02, seekSeconds: 0.01 };

/**
 * Splices that match about equally well, which smooth bass-only audio has many of one period apart.
 * A share of the match score is therefore taken off in proportion to the distance from the nominal position.
 */
const NOMINAL_BIAS = 0.04;
/** The search compares every Nth sample then refines around the best match */
const DEFAULT_SEARCH_STRIDES = [4, 1];
const INPUT_RING_SIZE = 1 << 16;
const MIN_STRETCH_RING_SIZE = 1 << 15;
const GRAIN_RING_SIZE = 1 << 12;
/** Output samples per render quantum the stretched buffer must be able to cover */
const QUANTUM_MARGIN = 128;
/** Cutoff of the anti-aliasing filter used when the pitch goes up */
const ANTI_ALIAS_CUTOFF = 0.45;
const PRE_EMPHASIS = 0.7;

/** Transients. WSOLA copies the same stretch of input into several grains when it stretches and skips stretches when it compresses */
const ONSET_FAST_SECONDS = 0.0015;
const ONSET_SLOW_SECONDS = 0.03;
/** starts when the fast envelope is this many times the slow one and above ONSET_FLOOR */
const ONSET_RATIO = 3;
const ONSET_FLOOR = 0.004;
const ONSET_REFRACTORY_SECONDS = 0.04;

/** Detection lags the real start of the hit by about this much */
const ONSET_LAG_SECONDS = 0.001;

/** The protected region of a hit: this much before it, this much after it, with fades of the ramp length */
const TRANSIENT_PRE_SECONDS = 0.002;
const TRANSIENT_ATTACK_SECONDS = 0.008;
const TRANSIENT_RAMP_SECONDS = 0.0015;
const TRANSIENT_SEARCH_SECONDS = 0.0025;
/** Weight of the carrier inside the protected region, relative to the usual window (which is at most 1) */
const TRANSIENT_BOOST = 8;
/** Share of the weight other grains keep inside the protected region (never 0) */
const TRANSIENT_MUTE = 0.9;

/** Resampler: windowed sinc, flat to ~0.39 of the sample rate (18 kHz at 48 kHz) */
const SINC_HALF = 16;
const SINC_TAPS = SINC_HALF * 2;
const SINC_PHASES = 512;
const SINC_CUTOFF = 0.44;
const KAISER_BETA = 6;

/** Fourth order Butterworth low-pass: two biquads with these Q values */
const BUTTERWORTH_Q = [0.5411961, 1.3065630] as const;

export class Biquad {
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

  setHighpass(cutoff: number, q: number, sampleRate: number): void {
    const w0 = (2 * Math.PI * cutoff) / sampleRate;
    const cos = Math.cos(w0);
    const alpha = Math.sin(w0) / (2 * q);
    const a0 = 1 + alpha;
    this.b0 = (1 + cos) / 2 / a0;
    this.b1 = -(1 + cos) / a0;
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

interface Onset {
  /** Absolute input sample where the hit starts */
  pos: number;
  /** Whether a grain already carries this hit */
  owned: boolean;
}

interface Carrier {
  onset: Onset;
  /** Where the grain would start to put the hit exactly on time */
  source: number;
  /** The range of starts that keep the whole protected region inside the grain */
  lo: number;
  hi: number;
}

export class WsolaPitchShifter {
  private readonly channels: number;
  private readonly sampleRate: number;
  private readonly hop: number;
  private readonly frame: number;
  private readonly seek: number;
  private readonly preEmphasis: number;
  private readonly transients: boolean;
  private readonly searchStrides: number[];
  private readonly window: Float32Array;
  private readonly grainWindow: Float32Array;
  private readonly sinc: Float32Array;
  private readonly inputRing: Float32Array[];
  private readonly matchRing: Float32Array[];
  private readonly lastSample: Float32Array;
  private readonly stretchRing: Float32Array[];
  private readonly weightRing: Float32Array;
  private readonly stretchRingSize: number;
  private readonly grainIdeals = new Float64Array(GRAIN_RING_SIZE);
  private readonly filters: Biquad[];
  private readonly preRoll: number;
  private readonly attack: number;
  private readonly ramp: number;
  private readonly searchRange: number;
  private readonly refractory: number;
  private readonly onsetLag: number;
  private readonly fastCoefficient: number;
  private readonly slowCoefficient: number;
  private onsets: Onset[] = [];
  private readonly fast = new Float64Array(2);
  private readonly slow = new Float64Array(2);
  private sinceOnset = 0;

  private ratio = 1;
  private filtering = false;
  /** Input samples received */
  private written = 0;
  /** Grains placed */
  private grains = 0;
  /** Where the next grain starts in the input */
  private ideal = 0;
  /** Where the previous grain really started in the input, -1 before the first one */
  private previousSource = -1;
  /** Stretched samples that no later grain will change */
  private finalEnd = 0;
  private readPosition = 0;
  /** Stretched samples before this one are read and cleared */
  private clearedTo = 0;
  private primed = false;
  private outputCount = 0;
  private firstPrimeAt = -1;
  private primes = 0;

  constructor(sampleRate: number, channels = 2, profile: WsolaProfile = MUSIC_PROFILE) {
    this.sampleRate = sampleRate;
    this.channels = Math.max(1, channels);
    this.hop = Math.max(32, Math.round(sampleRate * profile.hopSeconds));
    this.frame = this.hop * 2;
    this.seek = Math.max(8, Math.round(sampleRate * profile.seekSeconds));
    this.preEmphasis = profile.preEmphasis ?? PRE_EMPHASIS;
    this.transients = profile.transients ?? true;
    const strides = profile.searchStrides ?? DEFAULT_SEARCH_STRIDES;
    this.searchStrides = strides.at(-1) === 1 ? strides : [...strides, 1];
    this.window = new Float32Array(this.frame);
    this.grainWindow = new Float32Array(this.frame);
    for (let i = 0; i < this.frame; i++) this.window[i] = 0.5 - 0.5 * Math.cos((2 * Math.PI * i) / this.frame);
    this.sinc = getSincTable();
    this.inputRing = Array.from({ length: this.channels }, () => new Float32Array(INPUT_RING_SIZE));
    this.matchRing = Array.from({ length: this.channels }, () => new Float32Array(INPUT_RING_SIZE));
    this.lastSample = new Float32Array(this.channels);
    this.stretchRingSize = 1 << Math.ceil(Math.log2(Math.max(MIN_STRETCH_RING_SIZE, this.frame * 4)));
    this.stretchRing = Array.from({ length: this.channels }, () => new Float32Array(this.stretchRingSize));
    this.weightRing = new Float32Array(this.stretchRingSize);
    this.filters = BUTTERWORTH_Q.map(() => new Biquad(this.channels));
    this.preRoll = Math.round(sampleRate * TRANSIENT_PRE_SECONDS);
    this.attack = Math.round(sampleRate * TRANSIENT_ATTACK_SECONDS);
    this.ramp = Math.max(1, Math.round(sampleRate * TRANSIENT_RAMP_SECONDS));
    this.searchRange = Math.max(4, Math.round(sampleRate * TRANSIENT_SEARCH_SECONDS));
    this.refractory = Math.round(sampleRate * ONSET_REFRACTORY_SECONDS);
    this.onsetLag = Math.round(sampleRate * ONSET_LAG_SECONDS);
    this.fastCoefficient = 1 - Math.exp(-1 / (sampleRate * ONSET_FAST_SECONDS));
    this.slowCoefficient = 1 - Math.exp(-1 / (sampleRate * ONSET_SLOW_SECONDS));
    this.sinceOnset = this.refractory;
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
    this.weightRing.fill(0);
    this.grainIdeals.fill(0);
    this.lastSample.fill(0);
    for (const filter of this.filters) filter.reset();
    this.onsets = [];
    this.fast.fill(0);
    this.slow.fill(0);
    this.sinceOnset = this.refractory;
    this.written = 0;
    this.grains = 0;
    this.ideal = 0;
    this.previousSource = -1;
    this.finalEnd = 0;
    this.readPosition = 0;
    this.clearedTo = 0;
    this.primed = false;
    this.outputCount = 0;
    this.firstPrimeAt = -1;
    this.primes = 0;
  }

  /** Samples between an input sample and the same sample at the output once playing */
  get latencySamples(): number {
    return this.hop + this.seek + this.frame;
  }

  /** Output samples before the first audio came out -1 while there is none. Fixed from then on */
  get startLatency(): number {
    return this.firstPrimeAt;
  }

  /** Input position of the sample being read, -1 while not playing */
  get outputInputPosition(): number {
    if (!this.primed || this.grains === 0) return -1;
    const grain = Math.floor(this.readPosition / this.hop);
    const mask = GRAIN_RING_SIZE - 1;
    const from = this.grainIdeals[grain & mask] ?? 0;
    const to = grain + 1 < this.grains ? (this.grainIdeals[(grain + 1) & mask] ?? 0) : this.ideal;
    return from + (to - from) * ((this.readPosition - grain * this.hop) / this.hop);
  }

  /** How many times the output started (again) after running out of audio. 1 in normal use */
  get primeCount(): number {
    return this.primes;
  }

  /** Processes `length` samples. A missing input channel repeats the first one, a missing input is silence */
  process(input: ArrayLike<Float32Array>, output: ArrayLike<Float32Array>, length: number): void {
    this.pushInput(input, length);
    this.placeGrains();
    this.render(output, length);
    this.outputCount += length;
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
        match[position] = sample - this.preEmphasis * previous;
        previous = sample;
      }
      this.lastSample[ch] = previous;
    }
    if (this.transients) this.detectOnsets(length);
    this.written += length;
  }

  /**
   * Marks the start of hits - the short-term level jumps over the recent one. Two levels are watched, the
   * pre-emphasised input and its second difference. The second difference stays small for low tones
   */
  private detectOnsets(length: number): void {
    const mask = INPUT_RING_SIZE - 1;
    const levels = [0, 0];
    for (let i = 0; i < length; i++) {
      const position = (this.written + i) & mask;
      levels[0] = 0;
      levels[1] = 0;
      for (let ch = 0; ch < this.channels; ch++) {
        levels[0] = (levels[0] ?? 0) + Math.abs(this.matchRing[ch]?.[position] ?? 0);
        const ring = this.inputRing[ch];
        if (ring) {
          levels[1] =
            (levels[1] ?? 0) + Math.abs((ring[position] ?? 0) - 2 * (ring[(position - 1) & mask] ?? 0) + (ring[(position - 2) & mask] ?? 0));
        }
      }
      let rising = false;
      for (let d = 0; d < 2; d++) {
        const level = (levels[d] ?? 0) / this.channels;
        const fast = (this.fast[d] ?? 0) + this.fastCoefficient * (level - (this.fast[d] ?? 0));
        this.fast[d] = fast;
        if (fast > ONSET_RATIO * (this.slow[d] ?? 0) + ONSET_FLOOR) rising = true;
        this.slow[d] = (this.slow[d] ?? 0) + this.slowCoefficient * (level - (this.slow[d] ?? 0));
      }
      if (rising && this.sinceOnset >= this.refractory) {
        this.onsets.push({ pos: this.written + i - this.onsetLag, owned: false });
        this.sinceOnset = 0;
      } else {
        this.sinceOnset++;
      }
    }
  }

  private placeGrains(): void {
    for (;;) {
      const ideal = Math.round(this.ideal);
      const lookahead = this.previousSource < 0 ? 0 : this.seek;
      if (this.written < ideal + lookahead + this.frame) return;
      while (this.onsets.length > 0 && (this.onsets[0]?.pos ?? 0) < ideal - this.frame * 3) this.onsets.shift();
      const carrier = this.findCarrier(ideal);
      if (carrier === "wait") return;
      const source = carrier
        ? this.findSource(carrier.source, this.searchRange, carrier.lo, carrier.hi)
        : this.findSource(ideal, this.seek);
      this.grainIdeals[this.grains & (GRAIN_RING_SIZE - 1)] = this.ideal;
      this.overlapAdd(source, carrier?.onset ?? null);
      this.previousSource = source;
      this.ideal += this.hop / this.ratio;
    }
  }

  /**
   * The unowned hit this grain should carry. A grain starting at `exact` has the hit at the very
   * output position the stretch gives it. That's taken as soon as such a grain keeps the whole protected
   * region inside. When that needs input that has not arrived yet, the grain waits as long as
   * the output has enough in reserve.
   */
  private findCarrier(ideal: number): Carrier | "wait" | null {
    if (!this.transients || this.onsets.length === 0) return null;
    const nextIdeal = ideal + this.hop / this.ratio;
    const oldest = this.written - INPUT_RING_SIZE + 1;
    const canWait = this.primed && this.finalEnd - this.readPosition > QUANTUM_MARGIN * Math.max(1, this.ratio) * 3 + SINC_TAPS;
    for (const onset of this.onsets) {
      if (onset.owned) continue;
      const first = onset.pos - this.preRoll - this.ramp;
      const last = onset.pos + this.attack + this.ramp;
      if (last <= ideal - this.seek) {
        onset.owned = true;
        continue;
      }
      const lo = Math.max(last - this.frame, ideal - this.frame, oldest, 0);
      const reachable = Math.min(first, ideal + this.frame);
      const hi = Math.min(reachable, this.written - this.frame);
      const exact = ideal + Math.round((onset.pos - ideal) * (1 - this.ratio));
      if (exact >= lo && exact <= hi) return { onset, source: exact, lo, hi };
      if (canWait && exact >= lo && exact <= reachable) return "wait";
      if (hi < lo) continue;
      if (nextIdeal - this.seek > first) return { onset, source: Math.min(hi, Math.max(lo, exact)), lo, hi };
    }
    return null;
  }

  /** The start near `center` whose first half best continues the samples that followed the previous grain */
  private findSource(center: number, range: number, minStart = Number.NEGATIVE_INFINITY, maxStart = Number.POSITIVE_INFINITY): number {
    const newest = this.written - this.frame;
    if (this.previousSource < 0) return Math.max(0, Math.min(center, newest));
    const template = this.previousSource + this.hop;
    const oldest = this.written - INPUT_RING_SIZE + 1;
    const lo = Math.max(center - range, 0, oldest, minStart);
    const hi = Math.min(center + range, newest, maxStart);
    if (hi < lo || template < oldest) return Math.max(0, Math.min(center, newest));
    let best = Math.min(hi, Math.max(lo, center));
    let from = lo;
    let to = hi;
    for (const stride of this.searchStrides) {
      const norm = this.templateNorm(template, stride);
      const score = (candidate: number) =>
        this.similarity(candidate, template, stride) / norm - (NOMINAL_BIAS * Math.abs(candidate - center)) / Math.max(1, range);
      let levelBest = Math.min(to, Math.max(from, best));
      let levelScore = score(levelBest);
      for (let candidate = from; candidate <= to; candidate += stride) {
        const value = score(candidate);
        if (value > levelScore) {
          levelScore = value;
          levelBest = candidate;
        }
      }
      best = levelBest;
      from = Math.max(lo, best - stride + 1);
      to = Math.min(hi, best + stride - 1);
    }
    return best;
  }

  /** Length of the template over the samples the similarity looks at to bring the scores to 1 at most */
  private templateNorm(template: number, stride: number): number {
    const mask = INPUT_RING_SIZE - 1;
    let energy = 0;
    for (const ring of this.matchRing) {
      for (let i = 0; i < this.hop; i += stride) {
        const a = ring[(template + i) & mask] ?? 0;
        energy += a * a;
      }
    }
    return Math.sqrt(energy) + 1e-9;
  }

  /** Normalised cross-correlation of the overlap region at `candidate` with the template over all channels */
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

  /** The window of the grain at `source`: the carrier of a hit gets it at full level, the others mute it */
  private buildWindow(source: number, carried: Onset | null): Float32Array {
    const gw = this.grainWindow;
    gw.set(this.window);
    if (!this.transients) return gw;
    for (const onset of this.onsets) {
      const start = onset.pos - this.preRoll - source;
      const end = onset.pos + this.attack - source;
      if (end + this.ramp <= 0 || start - this.ramp >= this.frame) continue;
      const carries = onset === carried;
      const mutesRest = !carries && !onset.owned && start - this.ramp >= 0;
      const from = Math.max(0, start - this.ramp);
      const to = mutesRest ? this.frame - 1 : Math.min(this.frame - 1, end + this.ramp);
      for (let i = from; i <= to; i++) {
        let mask = 1;
        if (i < start) mask = (i - (start - this.ramp)) / this.ramp;
        else if (i > end && !mutesRest) mask = 1 - (i - end) / this.ramp;
        mask = Math.max(0, Math.min(1, mask));
        const weight = gw[i] ?? 0;
        gw[i] = carries ? Math.max(weight, TRANSIENT_BOOST * mask) : weight * (1 - TRANSIENT_MUTE * mask);
      }
    }
    return gw;
  }

  private overlapAdd(source: number, carried: Onset | null): void {
    const inMask = INPUT_RING_SIZE - 1;
    const outMask = this.stretchRingSize - 1;
    const outPosition = this.grains * this.hop;
    const gw = this.buildWindow(source, carried);
    if (carried) carried.owned = true;
    for (let i = 0; i < this.frame; i++) {
      const index = (outPosition + i) & outMask;
      this.weightRing[index] = (this.weightRing[index] ?? 0) + (gw[i] ?? 0);
    }
    for (let ch = 0; ch < this.channels; ch++) {
      const input = this.inputRing[ch];
      const stretched = this.stretchRing[ch];
      if (!input || !stretched) continue;
      for (let i = 0; i < this.frame; i++) {
        const index = (outPosition + i) & outMask;
        stretched[index] = (stretched[index] ?? 0) + (gw[i] ?? 0) * (input[(source + i) & inMask] ?? 0);
      }
    }
    this.grains++;
    this.finalEnd = this.grains * this.hop;
    this.normalise(outPosition, this.finalEnd);
  }

  /** Divides finished samples by the weight summed into them where a carrier made it more than 1, which leaves the carrier's share of it */
  private normalise(from: number, to: number): void {
    const mask = this.stretchRingSize - 1;
    for (let j = from; j < to; j++) {
      const index = j & mask;
      const weight = this.weightRing[index] ?? 0;
      if (weight <= 1 + 1e-6) continue;
      const scale = 1 / weight;
      for (const stretched of this.stretchRing) stretched[index] = (stretched[index] ?? 0) * scale;
    }
  }

  private render(output: ArrayLike<Float32Array>, length: number): void {
    const mask = this.stretchRingSize - 1;
    const prime = this.hop + Math.ceil(QUANTUM_MARGIN * Math.max(1, this.ratio)) + SINC_TAPS;
    const channelCount = output.length;
    for (let n = 0; n < length; n++) {
      if (!this.primed && this.finalEnd - this.readPosition >= prime) {
        this.primed = true;
        this.primes++;
        if (this.firstPrimeAt < 0) this.firstPrimeAt = this.outputCount + n;
      }
      const index = Math.floor(this.readPosition);
      if (!this.primed || index + SINC_HALF >= this.finalEnd) {
        this.primed = false;
        for (let ch = 0; ch < channelCount; ch++) {
          const out = output[ch];
          if (out) out[n] = 0;
        }
        continue;
      }
      const row = Math.round((this.readPosition - index) * SINC_PHASES) * SINC_TAPS;
      const first = index - (SINC_HALF - 1);
      for (let ch = 0; ch < channelCount; ch++) {
        const out = output[ch];
        const stretched = this.stretchRing[Math.min(ch, this.channels - 1)];
        if (!out || !stretched) continue;
        let sum = 0;
        for (let k = 0; k < SINC_TAPS; k++) sum += (this.sinc[row + k] ?? 0) * (stretched[(first + k) & mask] ?? 0);
        out[n] = sum;
      }
      this.readPosition += this.ratio;
    }
    // Overlap-add adds into the ring, so what has been read has to be emptied for the next lap
    const done = Math.floor(this.readPosition) - SINC_HALF - 1;
    while (this.clearedTo < done) {
      const slot = this.clearedTo & mask;
      this.weightRing[slot] = 0;
      for (const stretched of this.stretchRing) stretched[slot] = 0;
      this.clearedTo++;
    }
  }
}
