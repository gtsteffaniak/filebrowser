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

class PitchShifterProcessor extends AudioWorkletProcessor {
  private readonly shifter: WsolaPitchShifter;
  private alive = true;

  static get parameterDescriptors() {
    return [
      {
        name: "ratio",
        defaultValue: 1,
        minValue: MIN_PITCH_RATIO,
        maxValue: MAX_PITCH_RATIO,
        automationRate: "k-rate",
      },
    ];
  }

  constructor(options?: { processorOptions?: Partial<WsolaProfile> }) {
    super(options);
    this.shifter = new WsolaPitchShifter(sampleRate, 2, { ...MUSIC_PROFILE, ...options?.processorOptions });
    this.port.onmessage = (event: MessageEvent) => {
      if (event.data === "dispose") this.alive = false;
      else if (event.data === "reset") this.shifter.reset();
    };
  }

  process(inputs: Float32Array[][], outputs: Float32Array[][], parameters: Record<string, Float32Array>): boolean {
    const output = outputs[0];
    if (!output?.length) return this.alive;
    this.shifter.setRatio(parameters.ratio?.[0] ?? 1);
    this.shifter.process(inputs[0] ?? [], output, output[0]?.length ?? 128);
    return this.alive;
  }
}

registerProcessor("wsola-pitch-shifter", PitchShifterProcessor);
