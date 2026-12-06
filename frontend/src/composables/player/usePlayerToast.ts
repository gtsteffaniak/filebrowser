import { computed, onBeforeUnmount, shallowRef, watch, type Ref } from "vue";
import type { PlaybackLoop } from "@/types/media.ts";

export interface PlayerToast {
  icon: string;
  message: string;
  /** Colored dot shown after the message (loop on/off) */
  state?: "on" | "off";
}

interface PlayerToastSources {
  toastVisible: Readonly<Ref<boolean>>;
  toastCount?: Readonly<Ref<number>>;
  toastType: Readonly<Ref<"mode" | "loop" | "cleared">>;
  toastIcon: Readonly<Ref<string>>;
  playbackModeMessage: Readonly<Ref<string>>;
  loop: Readonly<Ref<PlaybackLoop>>;
  speedToastVisible: Readonly<Ref<boolean>>;
  speedToastMessage: Readonly<Ref<string>>;
}

export function usePlayerToast(sources: PlayerToastSources) {
  const menuToast = shallowRef<PlayerToast | null>(null);
  let menuToastTimeout: ReturnType<typeof setTimeout> | null = null;

  function showPlayerToast(toast: PlayerToast): void {
    if (menuToastTimeout) clearTimeout(menuToastTimeout);
    menuToast.value = toast;
    menuToastTimeout = setTimeout(() => {
      menuToast.value = null;
    }, 1500);
  }
  watch(
    () => [sources.toastVisible.value, sources.toastCount?.value],
    () => {
      if (sources.toastVisible.value) menuToast.value = null;
    },
  );
  onBeforeUnmount(() => {
    if (menuToastTimeout) clearTimeout(menuToastTimeout);
  });

  const playerToast = computed<PlayerToast | null>(() => {
    if (sources.speedToastVisible.value) {
      return { icon: "speed", message: sources.speedToastMessage.value };
    }
    if (menuToast.value) return menuToast.value;
    if (!sources.toastVisible.value) return null;
    return {
      icon: sources.toastIcon.value,
      message: sources.playbackModeMessage.value,
      state: sources.toastType.value === "loop" ? (sources.loop.value !== "off" ? "on" : "off") : undefined,
    };
  });

  return { playerToast, showPlayerToast };
}
