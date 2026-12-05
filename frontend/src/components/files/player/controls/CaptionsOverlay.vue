<template>
  <div ref="root" class="media-captions-overlay" aria-hidden="true"></div>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, useTemplateRef, watch } from "vue";

const props = defineProps<{ media: HTMLVideoElement | null }>();

const root = useTemplateRef<HTMLElement>("root");
let track: TextTrack | null = null;
let tracks: TextTrackList | null = null;

function findShowingTrack(): TextTrack | null {
  if (!tracks) return null;
  return (
    Array.from(tracks).find(
      (candidate) => candidate.mode === "showing" && (candidate.kind === "captions" || candidate.kind === "subtitles"),
    ) ?? null
  );
}

function render(): void {
  const element = root.value;
  if (!element) return;
  const lines: HTMLElement[] = [];
  const cues = track?.activeCues;
  if (cues && typeof VTTCue !== "undefined") {
    for (const cue of Array.from(cues)) {
      if (!(cue instanceof VTTCue)) continue;
      const line = document.createElement("div");
      line.appendChild(cue.getCueAsHTML());
      lines.push(line);
    }
  }
  element.replaceChildren(...lines);
}

function sync(): void {
  const next = findShowingTrack();
  if (next !== track) {
    track?.removeEventListener("cuechange", render);
    track = next;
    track?.addEventListener("cuechange", render);
  }
  render();
}

function detach(): void {
  tracks?.removeEventListener("change", sync);
  tracks?.removeEventListener("addtrack", sync);
  tracks?.removeEventListener("removetrack", sync);
  track?.removeEventListener("cuechange", render);
  track = null;
  tracks = null;
}

watch(
  () => props.media,
  (media) => {
    detach();
    tracks = media?.textTracks ?? null;
    tracks?.addEventListener("change", sync);
    tracks?.addEventListener("addtrack", sync);
    tracks?.addEventListener("removetrack", sync);
    sync();
  },
  { immediate: true, flush: "post" },
);

onBeforeUnmount(detach);
onMounted(sync);
</script>

<style scoped>
/* Native cues are hidden and drawn here */
.media-captions-overlay {
  position: absolute;
  inset-inline: 0;
  bottom: 0;
  z-index: 3;
  box-sizing: border-box;
  padding: 0 4%;
  display: flex;
  flex-direction: column;
  align-items: center;
  pointer-events: none;
  user-select: none;
  text-align: center;
  white-space: pre-wrap;
  color: #fff;
  font-size: var(--fb-captions-font-size, max(24px, 4vmin));
  font-weight: 700;
  line-height: 120%;
  text-shadow:
    0.0625em 0.0625em 0 #000,
    -0.0625em 0.0625em 0 #000,
    -0.0625em -0.0625em 0 #000,
    0.0625em -0.0625em 0 #000,
    0 0.08em 0.2em rgb(0 0 0 / 55%);
  translate: 0 var(--media-caption-track-y, 0);
  transition: translate var(--media-caption-track-duration, 0s) ease-out;
  transition-delay: var(--media-caption-track-delay, 0s);
}

.media-captions-overlay:empty {
  display: none;
}
</style>
