import { shallowRef } from "vue";
import { acquireMediaAudioGraph, closeMediaAudioGraph, resumeMediaAudioGraph } from "@/player/audio/mediaAudioGraph.ts";

interface AudioVisualizerOptions {
  /** The <audio> element the graph is built on. */
  getMediaElement: () => HTMLMediaElement | null | undefined;
}

/**
 * Exposes the shared media audio graph to the visualizer tab. The graph outlives
 * `cleanupAudioVisualizer()` and is only closed with `{ close: true }`.
 */
export function useAudioVisualizer({ getMediaElement }: AudioVisualizerOptions) {
  const audioContext = shallowRef<AudioContext | null>(null);
  const audioSource = shallowRef<MediaElementAudioSourceNode | null>(null);
  let audioGraphInitialized = false;
  let acquiredElement: HTMLMediaElement | null = null;

  /** Called once, when the visualizer tab of the audio panel asks for the graph. */
  function setupAudioVisualizer(): void {
    if (audioGraphInitialized) return;
    const audio = getMediaElement();
    if (!audio) return;
    const graph = acquireMediaAudioGraph(audio);
    if (!graph) return;
    acquiredElement = audio;
    audioContext.value = graph.context;
    audioSource.value = graph.source;
    audioGraphInitialized = true;
  }

  function cleanupAudioVisualizer({ close = false }: { close?: boolean } = {}): void {
    audioSource.value = null;
    audioContext.value = null;
    audioGraphInitialized = false;
    if (close) {
      closeMediaAudioGraph(acquiredElement);
      acquiredElement = null;
    }
  }

  return { audioContext, audioSource, setupAudioVisualizer, resumeAudioGraph: resumeMediaAudioGraph, cleanupAudioVisualizer };
}
