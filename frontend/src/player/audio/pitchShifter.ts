// biome-ignore lint/correctness/noUnresolvedImports: Vite turns ?worker&url into the URL of the separately bundled file
import pitchShifterProcessorUrl from "./pitchShifterProcessor.ts?worker&url";
import { MUSIC_SHIFTER, type PitchShifterProfile } from "./pitchShifterProfile.ts";

export interface PitchShifter {
  input: AudioNode;
  output: AudioNode;
  /** Frequency ratio: 1 keeps the pitch, 2 is an octave up, 0.5 an octave down */
  setRatio(ratio: number): void;
  /** Drops buffered audio and resumes processing, call before the shifter is put back into the signal path */
  reset(): void;
  /** Stops DSP work while the shifter is bypassed */
  deactivate(): void;
  dispose(): void;
}

/** Must match the name registered in `pitchShifterProcessor.ts` */
const PROCESSOR_NAME = "wsola-pitch-shifter";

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

/** AudioWorklet only exists on secure pages (https or localhost). Without it there is no pitch shifter at all, so the manual pitch control is disabled */
export function isPitchShiftSupported(): boolean {
  return typeof window !== "undefined" && window.isSecureContext && typeof AudioWorkletNode !== "undefined";
}

/** The pitch shifter of the media audio graph WSOLA in an AudioWorklet. Rejects where that is not available */
export async function createPitchShifter(
  context: AudioContext,
  profile: PitchShifterProfile = MUSIC_SHIFTER,
  onProcessorError?: () => void,
): Promise<PitchShifter> {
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
  if (onProcessorError) node.onprocessorerror = onProcessorError;
  const active = node.parameters.get("active");
  let initial = true;
  let lastRatio = Number.NaN;
  return {
    input: node,
    output: node,
    setRatio(value: number): void {
      if (value === lastRatio) return;
      lastRatio = value;
      node.port.postMessage({ ratio: value, immediate: initial });
      initial = false;
    },
    reset(): void {
      if (active) active.value = 1;
      node.port.postMessage("reset");
    },
    deactivate(): void {
      if (active) active.value = 0;
      node.port.postMessage("inactive");
    },
    dispose(): void {
      if (active) active.value = 0;
      node.port.postMessage("dispose");
      node.disconnect();
    },
  };
}
