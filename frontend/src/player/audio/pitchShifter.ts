// biome-ignore lint/correctness/noUnresolvedImports: Vite turns ?worker&url into the URL of the separately bundled file
import pitchShifterProcessorUrl from "./pitchShifterProcessor.ts?worker&url";
import { MUSIC_PROFILE, type WsolaProfile } from "./wsolaPitchShifter.ts";

export interface PitchShifter {
  input: AudioNode;
  output: AudioNode;
  /** Frequency ratio: 1 keeps the pitch, 2 is an octave up, 0.5 an octave down */
  setRatio(ratio: number): void;
  /** Drops buffered audio, call before the shifter is put back into the signal path */
  reset(): void;
  dispose(): void;
}

/** Must match the name registered in `pitchShifterProcessor.ts` */
const PROCESSOR_NAME = "wsola-pitch-shifter";
const RATIO_SMOOTHING = 0.02;

const loadedModules = new WeakMap<BaseAudioContext, Promise<void>>();

/** A processor can only be registered once per context */
function loadProcessorModule(context: BaseAudioContext): Promise<void> {
  let loaded = loadedModules.get(context);
  if (!loaded) {
    if (!context.audioWorklet) {
      return Promise.reject(new Error("AudioWorklet is not available on this page"));
    }
    loaded = context.audioWorklet.addModule(pitchShifterProcessorUrl);
    loadedModules.set(context, loaded);
    loaded.catch(() => loadedModules.delete(context));
  }
  return loaded;
}

/**
 * AudioWorklet only exists on secure pages (https or localhost). Without it there is no pitch shifter at
 * all, so the manual pitch control is disabled there rather than replaced with a worse one.
 */
export function isPitchShiftSupported(): boolean {
  return typeof window !== "undefined" && window.isSecureContext && typeof AudioWorkletNode !== "undefined";
}

/** The pitch shifter of the media audio graph: a WSOLA shifter in an AudioWorklet. Rejects where that is not available. */
export async function createPitchShifter(context: AudioContext, profile: WsolaProfile = MUSIC_PROFILE): Promise<PitchShifter> {
  await loadProcessorModule(context);
  const node = new AudioWorkletNode(context, PROCESSOR_NAME, {
    numberOfInputs: 1,
    numberOfOutputs: 1,
    outputChannelCount: [2],
    channelCount: 2,
    channelCountMode: "explicit",
    channelInterpretation: "speakers",
    processorOptions: profile,
  });
  const ratio = node.parameters.get("ratio");
  let initial = true;
  return {
    input: node,
    output: node,
    setRatio(value: number): void {
      if (!ratio) return;
      if (initial) {
        ratio.value = value;
        initial = false;
      } else {
        ratio.setTargetAtTime(value, context.currentTime, RATIO_SMOOTHING);
      }
    },
    reset(): void {
      node.port.postMessage("reset");
    },
    dispose(): void {
      node.port.postMessage("dispose");
      node.disconnect();
    },
  };
}
