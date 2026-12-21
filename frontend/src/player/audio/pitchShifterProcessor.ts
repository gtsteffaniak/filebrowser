// AudioWorklet entry of the pitch shifter. It is bundled on its own (`?worker&url` in `pitchShifter.ts`)

import { createPitchShifterDsp, MUSIC_SHIFTER, type PitchShifterDsp, type PitchShifterProfile } from "./pitchShifterProfile.ts";
import { MAX_PITCH_RATIO, MIN_PITCH_RATIO } from "./wsolaPitchShifter.ts";

interface WorkletProcessorBase {
  readonly port: MessagePort;
}
interface WorkletOptions {
  processorOptions?: PitchShifterProfile;
}
declare const AudioWorkletProcessor: new (options?: WorkletOptions) => WorkletProcessorBase;
declare function registerProcessor(name: string, processor: new (options?: WorkletOptions) => WorkletProcessorBase): void;
declare const sampleRate: number;

const RATIO_SMOOTHING_SECONDS = 0.02;
const RATIO_SETTLED = 1e-4;
const RENDER_QUANTUM = 128;

class PitchShifterProcessor extends AudioWorkletProcessor {
  static get parameterDescriptors() {
    return [{ name: "active", defaultValue: 0, minValue: 0, maxValue: 1, automationRate: "k-rate" }];
  }
  private readonly shifter: PitchShifterDsp;
  private alive = true;
  private inactive = true;
  private target = 1;
  private current = 1;
  private readonly smoothing = 1 - Math.exp(-RENDER_QUANTUM / (sampleRate * RATIO_SMOOTHING_SECONDS));

  constructor(options?: WorkletOptions) {
    super(options);
    this.shifter = createPitchShifterDsp(sampleRate, 2, options?.processorOptions ?? MUSIC_SHIFTER);
    this.port.onmessage = (event: MessageEvent) => {
      const data = event.data;
      if (data === "dispose") {
        this.alive = false;
        this.port.close();
      }
      else if (data === "inactive") this.inactive = true;
      else if (data === "reset") {
        this.inactive = false;
        this.current = this.target;
        this.shifter.reset();
      }
      else if (typeof data === "object" && data !== null) {
        this.target = Math.min(MAX_PITCH_RATIO, Math.max(MIN_PITCH_RATIO, Number(data.ratio) || 1));
        if (data.immediate) this.current = this.target;
      }
    };
  }

  process(inputs: Float32Array[][], outputs: Float32Array[][], parameters: Record<string, Float32Array>): boolean {
    const output = outputs[0];
    if (!output?.length || this.inactive || (parameters.active?.[0] ?? 0) < 0.5) return this.alive;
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
