import { shallowRef } from "vue";
import { createPitchShifter, type PitchShifter } from "./pitchShifter.ts";
import { MUSIC_SHIFTER, VIDEO_SHIFTER } from "./pitchShifterProfile.ts";

export interface MediaAudioGraph {
  element: HTMLMediaElement;
  context: AudioContext;
  source: MediaElementAudioSourceNode;
  shifter: PitchShifter | null;
  /** The shifter is created asynchronously, the worklet module has to load first */
  shifterLoading: boolean;
  /** The latest ratio asked for, null while the shifter should be bypassed */
  wantedRatio: number | null;
  shifted: boolean;
  removeDiscontinuityHandlers: () => void;
}

type AudioContextConstructor = typeof AudioContext;

let current: MediaAudioGraph | null = null;
export const unshiftedElement = shallowRef<HTMLMediaElement | null>(null);
const unwrappableElements = new WeakSet<HTMLMediaElement>();
const DISCONTINUITY_EVENTS = ["seeking", "emptied", "loadstart"] as const;

function addDiscontinuityHandlers(graph: MediaAudioGraph): () => void {
  const onDiscontinuity = () => {
    if (graph.shifted) graph.shifter?.reset();
  };
  for (const name of DISCONTINUITY_EVENTS) graph.element.addEventListener(name, onDiscontinuity);
  return () => {
    for (const name of DISCONTINUITY_EVENTS) graph.element.removeEventListener(name, onDiscontinuity);
  };
}

function closeGraph(graph: MediaAudioGraph): void {
  graph.removeDiscontinuityHandlers();
  try {
    graph.shifter?.dispose();
    graph.context.close().catch(() => {});
  } catch (_) {
    /* ignore */
  }
}

function getExistingGraph(element: HTMLMediaElement): MediaAudioGraph | null {
  return current && current.element === element && current.context.state !== "closed" ? current : null;
}

/**
 * The element graph: src -> dest, with the pitch shifter switched in when asked.
 * An element can only be wrapped once, so the graph lives until `closeMediaAudioGraph()`.
 */
export function acquireMediaAudioGraph(element: HTMLMediaElement): MediaAudioGraph | null {
  const existing = getExistingGraph(element);
  if (existing) return existing;
  if (unwrappableElements.has(element)) return null;
  if (current) {
    closeGraph(current);
    current = null;
  }
  const AudioContextCtor: AudioContextConstructor | undefined =
    window.AudioContext || (window as Window & { webkitAudioContext?: AudioContextConstructor }).webkitAudioContext;
  if (!AudioContextCtor) return null;
  let context: AudioContext | null = null;
  try {
    context = new AudioContextCtor({ latencyHint: "playback" });
    const source = context.createMediaElementSource(element);
    source.connect(context.destination);
    const graph: MediaAudioGraph = {
      element,
      context,
      source,
      shifter: null,
      shifterLoading: false,
      wantedRatio: null,
      shifted: false,
      removeDiscontinuityHandlers: () => {},
    };
    graph.removeDiscontinuityHandlers = addDiscontinuityHandlers(graph);
    current = graph;
    return graph;
  } catch (err) {
    console.warn("Media audio graph creation failed:", err);
    unwrappableElements.add(element);
    try {
      context?.close();
    } catch (_) {
      /* ignore */
    }
    return null;
  }
}

/** Closes the audio graph only when it belongs to the element */
export function closeMediaAudioGraph(element: HTMLMediaElement | null | undefined): void {
  if (!element) return;
  if (unshiftedElement.value === element) unshiftedElement.value = null;
  if (current?.element !== element) return;
  closeGraph(current);
  current = null;
}

/** Browsers suspend a context created before a user gesture, this resumes it when playback starts */
export function resumeMediaAudioGraph(): void {
  const context = current?.context;
  if (!context || context.state === "running" || context.state === "closed") return;
  try {
    context.resume()?.catch((err: unknown) => console.warn("Audio graph resume failed:", err));
  } catch (err) {
    console.warn("Audio graph resume failed:", err);
  }
}

function setShifted(graph: MediaAudioGraph, shifted: boolean): void {
  const { shifter, source, context } = graph;
  if (!shifter || graph.shifted === shifted) return;
  if (shifted) {
    shifter.reset();
    source.disconnect(context.destination);
    source.connect(shifter.input);
    shifter.output.connect(context.destination);
  } else {
    shifter.deactivate();
    shifter.output.disconnect(context.destination);
    source.disconnect(shifter.input);
    source.connect(context.destination);
  }
  graph.shifted = shifted;
}

/** Puts the shifter in the signal path with the latest ratio asked for, or leaves it bypassed */
function applyWantedRatio(graph: MediaAudioGraph): void {
  const { shifter, wantedRatio } = graph;
  if (!shifter || wantedRatio === null) return;
  shifter.setRatio(wantedRatio);
  setShifted(graph, true);
  unshiftedElement.value = null;
  resumeMediaAudioGraph();
}

function dropFailedShifter(graph: MediaAudioGraph, failed: PitchShifter): void {
  if (current !== graph || graph.shifter !== failed) return;
  if (graph.wantedRatio !== null) unshiftedElement.value = graph.element;
  graph.wantedRatio = null;
  try {
    setShifted(graph, false);
  } finally {
    graph.shifter = null;
    failed.dispose();
  }
}

async function loadShifter(graph: MediaAudioGraph): Promise<void> {
  try {
    // Video gets shorter grains: the longer ones that suit music delay the audio enough to show as lip-sync offset
    const profile = graph.element instanceof HTMLVideoElement ? VIDEO_SHIFTER : MUSIC_SHIFTER;
    const shifter = await createPitchShifter(graph.context, profile, () => dropFailedShifter(graph, shifter));
    if (current !== graph || graph.context.state === "closed") {
      shifter.dispose();
      return;
    }
    graph.shifter = shifter;
    applyWantedRatio(graph);
  } catch (err) {
    if (current === graph && graph.wantedRatio !== null) unshiftedElement.value = graph.element;
    throw err;
  } finally {
    graph.shifterLoading = false;
  }
}

/** A ratio shifts the pitch through the shifter, null bypasses it. The first ratio applies once the shifter has loaded. */
export function setMediaPitchRatio(element: HTMLMediaElement, ratio: number | null): void {
  try {
    if (ratio === null) {
      unshiftedElement.value = null;
      const existing = getExistingGraph(element);
      if (!existing) return;
      existing.wantedRatio = null;
      setShifted(existing, false);
      return;
    }
    const graph = acquireMediaAudioGraph(element);
    if (!graph) {
      unshiftedElement.value = element;
      return;
    }
    graph.wantedRatio = ratio;
    if (graph.shifter) {
      applyWantedRatio(graph);
    } else if (!graph.shifterLoading) {
      graph.shifterLoading = true;
      loadShifter(graph).catch((err: unknown) => console.warn("Pitch shifter failed:", err));
    }
    resumeMediaAudioGraph();
  } catch (err) {
    unshiftedElement.value = element;
    console.warn("Pitch shift failed:", err);
  }
}
