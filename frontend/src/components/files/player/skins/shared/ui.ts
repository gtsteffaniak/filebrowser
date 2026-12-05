// UI components and icons used by the video and audio skin. Each skin component imports this and adds only what it needs.
import "@videojs/html/i18n";
import { registerIcons } from "@videojs/html/icons/element/register";
import {
  checkIcon,
  chevronIcon,
  gearIcon,
  pauseIcon,
  playIcon,
  restartIcon,
  seekIcon,
  speedIcon,
  spinnerIcon,
  switchesIcon,
  volumeHighIcon,
  volumeLowIcon,
  volumeOffIcon,
} from "@videojs/html/icons/neutral";
import "@videojs/html/ui/container";
import "@videojs/html/ui/buffering-indicator";
import "@videojs/html/ui/error-dialog";
import "@videojs/html/ui/dialog-backdrop";
import "@videojs/html/ui/dialog-popup";
import "@videojs/html/ui/dialog-title";
import "@videojs/html/ui/dialog-description";
import "@videojs/html/ui/dialog-close";
import "@videojs/html/ui/controls";
import "@videojs/html/ui/controls-content";
import "@videojs/html/ui/tooltip-group";
import "@videojs/html/ui/controls-group";
import "@videojs/html/ui/tooltip";
import "@videojs/html/ui/tooltip-label";
import "@videojs/html/ui/tooltip-shortcut";
import "@videojs/html/ui/seek-button";
import "@videojs/html/ui/play-button";
import "@videojs/html/ui/slider-track";
import "@videojs/html/ui/slider-fill";
import "@videojs/html/ui/slider-thumb";
import "@videojs/html/ui/mute-button";
import "@videojs/html/ui/volume-popover";
import "@videojs/html/ui/volume-slider";
import "@videojs/html/ui/time-group";
import "@videojs/html/ui/time";
import "@videojs/html/ui/time-separator";
import "@videojs/html/ui/menu";
import "@videojs/html/ui/menu-content";
import "@videojs/html/ui/menu-item";
import "@videojs/html/ui/menu-separator";
import "@videojs/html/ui/menu-radio-group";
import "@videojs/html/ui/menu-radio-item";
import "@videojs/html/ui/menu-item-indicator";
import "@videojs/html/ui/playback-rate-radio-group";
import "@videojs/html/ui/hotkey";
import "@videojs/html/ui/gesture";
import "@videojs/html/ui/status-announcer";
import "@videojs/html/ui/volume-indicator";
import "@videojs/html/ui/volume-indicator-fill";
import "@videojs/html/ui/volume-indicator-value";
import "@videojs/html/ui/status-indicator";
import "@videojs/html/ui/seek-indicator";
import "@videojs/html/ui/seek-indicator-value";

registerIcons("neutral", {
	check: checkIcon,
	chevron: chevronIcon,
	gear: gearIcon,
	pause: pauseIcon,
	play: playIcon,
	restart: restartIcon,
	seek: seekIcon,
	speed: speedIcon,
	spinner: spinnerIcon,
	switches: switchesIcon,
	"volume-high": volumeHighIcon,
	"volume-low": volumeLowIcon,
	"volume-off": volumeOffIcon
});

export function pressHotkey(event: Event, key: "ArrowLeft" | "ArrowRight" | "k" | "c" | "f" | "i" | "m"): void {
  const button = event.currentTarget;
  if (!(button instanceof Element) || (event instanceof KeyboardEvent && event.target !== button)) return;
  const container = button.closest("media-container");
  if (!container) return;
  event.stopImmediatePropagation();
  event.preventDefault();
  container.dispatchEvent(new KeyboardEvent("keydown", { key, code: key, bubbles: true, cancelable: true }));
}
