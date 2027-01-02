import type { DefineComponent, HTMLAttributes } from "vue";

type CustomElement = DefineComponent<HTMLAttributes>;

declare module "vue" {
  interface GlobalComponents {
    "media-buffering-indicator": CustomElement;
    "media-captions-button": CustomElement;
    "media-captions-radio-group": CustomElement;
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
    "media-i18n": CustomElement;
    "media-icon": CustomElement;
    "media-menu-radio-group": CustomElement;
    "media-menu": CustomElement;
    "media-menu-content": CustomElement;
    "media-menu-item": CustomElement;
    "media-menu-item-indicator": CustomElement;
    "media-menu-radio-item": CustomElement;
    "media-menu-separator": CustomElement;
    "media-mute-button": CustomElement;
    "media-pip-button": CustomElement;
    "media-play-button": CustomElement;
    "media-playback-rate-button": CustomElement;
    "media-playback-rate-radio-group": CustomElement;
    "media-poster": CustomElement;
    "media-seek-button": CustomElement;
    "media-seek-indicator": CustomElement;
    "media-seek-indicator-value": CustomElement;
    "media-slider": CustomElement;
    "media-slider-buffer": CustomElement;
    "media-slider-fill": CustomElement;
    "media-slider-preview": CustomElement;
    "media-slider-thumb": CustomElement;
    "media-slider-track": CustomElement;
    "media-status-announcer": CustomElement;
    "media-status-indicator": CustomElement;
    "media-status-indicator-value": CustomElement;
    "media-text": CustomElement;
    "media-time": CustomElement;
    "media-time-group": CustomElement;
    "media-time-separator": CustomElement;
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
