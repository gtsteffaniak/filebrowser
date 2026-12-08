import { getters, state } from "@/store/index.ts";
import { showPlaybackSpeedPrompt, stepPlaybackSpeed } from "./usePlaybackSpeed.ts";

interface MediaKeyboardOptions {
  getPreviewType: () => "audio" | "video";
  cyclePlaybackModes: () => void;
  toggleSingleLoop: () => void;
  showQueuePrompt: () => void;
  /** Opens/closes the desktop side panel (audio only). */
  toggleDesktopPanel: () => void;
  /** The skin's `<media-container>`; its ArrowLeft/ArrowRight seek hotkeys are guarded when given. */
  getContainer?: () => HTMLElement | null | undefined;
}

/** Player shortcuts */
export function useMediaKeyboard(options: MediaKeyboardOptions) {
  function handleKeydown(event: KeyboardEvent): void {
    if (event.repeat || !event.key) return;
    if (event.ctrlKey || event.metaKey || event.altKey) return;
    const key = event.key.toLowerCase();
    const target = event.target as HTMLElement | null;
    if (target && (target.tagName === "INPUT" || target.tagName === "TEXTAREA" || target.tagName === "SELECT")) {
      return;
    }
    if (target === document.body && state.prompts.length === 0 && !event.shiftKey) {
      const forwarded = key === " " ? "k" : event.key === "ArrowLeft" || event.key === "ArrowRight" ? event.key : null;
      const container = options.getContainer?.();
      if (forwarded && container) {
        event.preventDefault();
        container.dispatchEvent(new KeyboardEvent("keydown", { key: forwarded, code: forwarded, bubbles: true, cancelable: true }));
        return;
      }
    }
    // 'P' and 'L' keys for playback mode and loop
    if ((key === "p" || key === "l") && state.prompts.length === 0) {
      event.stopPropagation();
      event.preventDefault();
      if (key === "p") options.cyclePlaybackModes();
      else options.toggleSingleLoop();
      return;
    }
    // 'S' key for the speed prompt, '<' and '>' keys to change speed
    if ((key === "s" || key === "<" || key === ">") && state.prompts.length === 0) {
      event.stopPropagation();
      event.preventDefault();
      if (key === "s") showPlaybackSpeedPrompt();
      else stepPlaybackSpeed(key === ">" ? 1 : -1);
      return;
    }
    // "Q" open/close panel on desktop audio, queue prompt on video
    if (key === "q") {
      if (options.getPreviewType() === "audio" && !getters.isMobile()) {
        if (state.prompts.length > 0) return;
        event.stopPropagation();
        event.preventDefault();
        options.toggleDesktopPanel();
      } else if (state.prompts.length === 0) {
        event.stopPropagation();
        event.preventDefault();
        options.showQueuePrompt();
      }
    }
  }

  /**
   * Keeps arrow-key seeking at the Video.js hotkey's 10 s step: held keys do not repeat, and a focused
   * time slider (which would step 1 s and block the hotkey) hands its arrows to the hotkey instead.
   */
  function guardSeekKeys(event: KeyboardEvent): void {
    if (!event.isTrusted || (event.key !== "ArrowLeft" && event.key !== "ArrowRight")) return;
    if (event.ctrlKey || event.metaKey || event.altKey || event.shiftKey) return;
    const target = event.target as Element | null;
    if (target?.closest?.("media-menu, media-menu-content, media-volume-slider, input, textarea, select")) return;
    const onSlider = Boolean(target?.closest?.("[data-time-slider]"));
    if (!event.repeat && !onSlider) return;
    event.stopPropagation();
    event.preventDefault();
    if (!event.repeat) {
      options.getContainer?.()?.dispatchEvent(
        new KeyboardEvent("keydown", { key: event.key, code: event.code, bubbles: true, cancelable: true }),
      );
    }
  }

  let guardedContainer: HTMLElement | null = null;

  function attachKeyboard(): void {
    document.addEventListener("keydown", handleKeydown);
    guardedContainer = options.getContainer?.() ?? null;
    guardedContainer?.addEventListener("keydown", guardSeekKeys, true);
  }

  function detachKeyboard(): void {
    document.removeEventListener("keydown", handleKeydown);
    guardedContainer?.removeEventListener("keydown", guardSeekKeys, true);
    guardedContainer = null;
  }

  return { attachKeyboard, detachKeyboard };
}
