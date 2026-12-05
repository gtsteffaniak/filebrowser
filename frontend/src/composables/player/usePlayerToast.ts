import { computed, type Ref } from "vue";
import type { PlaybackLoop } from "@/types/media.ts";

export interface PlayerToast {
  icon: string;
  message: string;
  /** Colored dot shown after the message (loop on/off) */
  state?: "on" | "off";
}

interface PlayerToastSources {
  toastVisible: Readonly<Ref<boolean>>;
  toastType: Readonly<Ref<"mode" | "loop" | "cleared">>;
  toastIcon: Readonly<Ref<string>>;
  playbackModeMessage: Readonly<Ref<string>>;
  loop: Readonly<Ref<PlaybackLoop>>;
  speedToastVisible: Readonly<Ref<boolean>>;
  speedToastMessage: Readonly<Ref<string>>;
}

/** The single toast the skin shows: the 2x speed while held, otherwise the playback mode / loop change. */
export function usePlayerToast(sources: PlayerToastSources) {
  return computed<PlayerToast | null>(() => {
    if (sources.speedToastVisible.value) {
      return { icon: "speed", message: sources.speedToastMessage.value };
    }
    if (!sources.toastVisible.value) return null;
    return {
      icon: sources.toastIcon.value,
      message: sources.playbackModeMessage.value,
      state: sources.toastType.value === "loop" ? (sources.loop.value !== "off" ? "on" : "off") : undefined,
    };
  });
}
