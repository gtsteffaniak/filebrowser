/**
 * AudioWorklet entry of the pitch shifter. It is bundled on its own (`?worker&url` in
 * `pitchShifter.ts`) and runs in the AudioWorkletGlobalScope, where none of the page's code exists.
 */
import { MAX_PITCH_RATIO, MIN_PITCH_RATIO, MUSIC_PROFILE, WsolaPitchShifter, type WsolaProfile } from "./wsolaPitchShifter.ts";

interface WorkletProcessorBase {
  readonly port: MessagePort;
}
declare const AudioWorkletProcessor: new (options?: { processorOptions?: Partial<WsolaProfile> }) => WorkletProcessorBase;
declare function registerProcessor(name: string, processor: new (options?: { processorOptions?: Partial<WsolaProfile> }) => WorkletProcessorBase): void;
declare const sampleRate: number;

const RATIO_SMOOTHING_SECONDS = 0.02;
const RATIO_SETTLED = 1e-4;
const RENDER_QUANTUM = 128;

class PitchShifterProcessor extends AudioWorkletProcessor {
  private readonly shifter: WsolaPitchShifter;
  private alive = true;
  private target = 1;
  private current = 1;
  private readonly smoothing = 1 - Math.exp(-RENDER_QUANTUM / (sampleRate * RATIO_SMOOTHING_SECONDS));

  constructor(options?: { processorOptions?: Partial<WsolaProfile> }) {
    super(options);
    this.shifter = new WsolaPitchShifter(sampleRate, 2, { ...MUSIC_PROFILE, ...options?.processorOptions });
    this.port.onmessage = (event: MessageEvent) => {
      const data = event.data;
      if (data === "dispose") this.alive = false;
      else if (data === "reset") this.shifter.reset();
      else if (typeof data === "object" && data !== null) {
        this.target = Math.min(MAX_PITCH_RATIO, Math.max(MIN_PITCH_RATIO, Number(data.ratio) || 1));
        if (data.immediate) this.current = this.target;
      }
    };
  }

  process(inputs: Float32Array[][], outputs: Float32Array[][]): boolean {
    const output = outputs[0];
    if (!output?.length) return this.alive;
    if (this.current !== this.target) {
      this.current += (this.target - this.current) * this.smoothing;
      if (Math.abs(this.target - this.current) < RATIO_SETTLED) this.current = this.target;
    }
    this.shifter.setRatio(this.current);
    this.shifter.process(inputs[0] ?? [], output, output[0]?.length ?? 128);
    return this.alive;
  }
}

registerProcessor("wsola-pitch-shifter", PitchShifterProcessor);
