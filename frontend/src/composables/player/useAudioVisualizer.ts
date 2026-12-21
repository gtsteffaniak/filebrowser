import { shallowRef } from "vue";
import { acquireMediaAudioGraph, resumeMediaAudioGraph } from "@/player/audio/mediaAudioGraph.ts";

interface AudioVisualizerOptions {
  /** The <audio> element the graph is built on. */
  getMediaElement: () => HTMLMediaElement | null | undefined;
}

/**
 * Exposes the shared media audio graph to the visualizer tab. The graph outlives
 * `cleanupAudioVisualizer()`, the player that owns the element closes it.
 */
export function useAudioVisualizer({ getMediaElement }: AudioVisualizerOptions) {
  const audioContext = shallowRef<AudioContext | null>(null);
  const audioSource = shallowRef<MediaElementAudioSourceNode | null>(null);
  let audioGraphInitialized = false;

  /** Called once, when the visualizer tab of the audio panel asks for the graph. */
  function setupAudioVisualizer(): void {
    if (audioGraphInitialized) return;
    const audio = getMediaElement();
    if (!audio) return;
    const graph = acquireMediaAudioGraph(audio);
    if (!graph) return;
    audioContext.value = graph.context;
    audioSource.value = graph.source;
    audioGraphInitialized = true;
  }

  function cleanupAudioVisualizer(): void {
    audioSource.value = null;
    audioContext.value = null;
    audioGraphInitialized = false;
  }

  return { audioContext, audioSource, setupAudioVisualizer, resumeAudioGraph: resumeMediaAudioGraph, cleanupAudioVisualizer };
}
