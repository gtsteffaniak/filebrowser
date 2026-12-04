import type { DefineComponent } from "vue";

type CustomElement = DefineComponent<Record<string, unknown>>;

declare module "vue" {
  interface GlobalComponents {
    "media-airplay-button": CustomElement;
    "media-audio-track-radio-group": CustomElement;
    "media-buffering-indicator": CustomElement;
    "media-captions-button": CustomElement;
    "media-captions-radio-group": CustomElement;
    "media-cast-button": CustomElement;
    "media-container": CustomElement;
    "media-controls": CustomElement;
    "media-controls-backdrop": CustomElement;
    "media-controls-content": CustomElement;
    "media-controls-group": CustomElement;
    "media-dialog-backdrop": CustomElement;
    "media-dialog-close": CustomElement;
    "media-dialog-description": CustomElement;
    "media-dialog-popup": CustomElement;
    "media-dialog-title": CustomElement;
    "media-error-dialog": CustomElement;
    "media-fullscreen-button": CustomElement;
    "media-gesture": CustomElement;
    "media-hotkey": CustomElement;
    "media-icon": CustomElement;
    "media-menu": CustomElement;
    "media-menu-content": CustomElement;
    "media-menu-item": CustomElement;
    "media-menu-separator": CustomElement;
    "media-mute-button": CustomElement;
    "media-pip-button": CustomElement;
    "media-play-button": CustomElement;
    "media-playback-rate-radio-group": CustomElement;
    "media-poster": CustomElement;
    "media-quality-radio-group": CustomElement;
    "media-seek-indicator": CustomElement;
    "media-seek-indicator-value": CustomElement;
    "media-slider-buffer": CustomElement;
    "media-slider-fill": CustomElement;
    "media-slider-preview": CustomElement;
    "media-slider-thumb": CustomElement;
    "media-slider-thumbnail": CustomElement;
    "media-slider-track": CustomElement;
    "media-slider-value": CustomElement;
    "media-status-announcer": CustomElement;
    "media-status-indicator": CustomElement;
    "media-status-indicator-value": CustomElement;
    "media-text": CustomElement;
    "media-time": CustomElement;
    "media-time-group": CustomElement;
    "media-time-separator": CustomElement;
    "media-time-slider": CustomElement;
    "media-time-slider-chapter-title": CustomElement;
    "media-title": CustomElement;
    "media-tooltip": CustomElement;
    "media-tooltip-group": CustomElement;
    "media-tooltip-label": CustomElement;
    "media-tooltip-shortcut": CustomElement;
    "media-volume-indicator": CustomElement;
    "media-volume-indicator-fill": CustomElement;
    "media-volume-indicator-value": CustomElement;
    "media-volume-popover": CustomElement;
    "media-volume-slider": CustomElement;
    "video-player": CustomElement;
  }
}
