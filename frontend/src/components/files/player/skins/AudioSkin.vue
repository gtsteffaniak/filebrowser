<template>
<media-container class="media-skin media-container audio-skin vjs-skin-host" data-theme="neutral" data-preset="audio">
<slot />
<media-error-dialog class="audio-dialog-root">
<media-dialog-backdrop data-interactive class="audio-dialog-backdrop">
</media-dialog-backdrop>
<media-dialog-popup data-interactive class="audio-dialog-popup">
<div class="audio-dialog-content">
<media-dialog-title class="audio-dialog-title">
</media-dialog-title>
<media-dialog-description class="audio-dialog-description">
</media-dialog-description>
</div>
<div class="audio-dialog-actions">
<media-dialog-close class="media-button audio-dialog-close">
</media-dialog-close>
</div>
</media-dialog-popup>
</media-error-dialog>
<div class="audio-controls-bar">
<media-controls visibility="always">
<media-controls-content class="audio-controls audio-controls-content">
<media-tooltip-group>
<media-controls-group class="audio-controls-start">
<media-seek-button :seconds="-10" class="media-button media-seek-button" id="vjs-W_MfTVYB-0-2-trigger" @click.capture="pressHotkey($event, 'ArrowLeft')" @keydown.enter.capture="pressHotkey($event, 'ArrowLeft')" @keyup.space.capture="pressHotkey($event, 'ArrowLeft')">
<div class="media-seek-button-content">
<media-icon family="neutral" name="seek" class="media-button-icon media-seek-button-backward-icon">
</media-icon>
<span class="media-seek-button-label media-seek-button-backward-label">10</span>
</div>
</media-seek-button>
<media-tooltip trigger="vjs-W_MfTVYB-0-2-trigger" boundary="viewport" side="top" class="media-popup media-popup-safe-area media-popup-transition media-popup-surface media-tooltip">
<media-tooltip-label>
</media-tooltip-label>
<media-tooltip-shortcut class="media-tooltip-shortcut">
</media-tooltip-shortcut>
</media-tooltip>
<div class="audio-play-button">
<media-buffering-indicator class="media-buffering-indicator audio-play-button-buffering-indicator">
<media-icon family="neutral" name="spinner" class="media-buffering-indicator-spinner-icon">
</media-icon>
</media-buffering-indicator>
<media-play-button class="media-button media-play-button" id="vjs-W_MfTVYB-0-trigger" @click.capture="pressHotkey($event, 'k')" @keydown.enter.capture="pressHotkey($event, 'k')" @keyup.space.capture="pressHotkey($event, 'k')">
<media-icon family="neutral" name="restart" class="media-button-icon media-play-button-restart-icon">
</media-icon>
<media-icon family="neutral" name="play" class="media-button-icon media-play-button-play-icon">
</media-icon>
<media-icon family="neutral" name="pause" class="media-button-icon media-play-button-pause-icon">
</media-icon>
</media-play-button>
<media-tooltip trigger="vjs-W_MfTVYB-0-trigger" boundary="viewport" side="top" class="media-popup media-popup-safe-area media-popup-transition media-popup-surface media-tooltip">
<media-tooltip-label>
</media-tooltip-label>
<media-tooltip-shortcut class="media-tooltip-shortcut">
</media-tooltip-shortcut>
</media-tooltip>
</div>
<media-seek-button :seconds="10" class="media-button media-seek-button" id="vjs-W_MfTVYB-0-3-trigger" @click.capture="pressHotkey($event, 'ArrowRight')" @keydown.enter.capture="pressHotkey($event, 'ArrowRight')" @keyup.space.capture="pressHotkey($event, 'ArrowRight')">
<div class="media-seek-button-content">
<media-icon family="neutral" name="seek" class="media-button-icon">
</media-icon>
<span class="media-seek-button-label media-seek-button-forward-label">10</span>
</div>
</media-seek-button>
<media-tooltip trigger="vjs-W_MfTVYB-0-3-trigger" boundary="viewport" side="top" class="media-popup media-popup-safe-area media-popup-transition media-popup-surface media-tooltip">
<media-tooltip-label>
</media-tooltip-label>
<media-tooltip-shortcut class="media-tooltip-shortcut">
</media-tooltip-shortcut>
</media-tooltip>
</media-controls-group>
<media-controls-group class="audio-time-slider-group">
<media-time-group class="media-time-group">
<media-time class="media-time-toggle" type="current" toggle>
</media-time>
<media-time-separator class="media-time-separator">
</media-time-separator>
<media-time class="media-time-duration-value" type="duration">
</media-time>
</media-time-group>
<slot name="time-slider" />
</media-controls-group>
<media-controls-group class="audio-controls-end">
<media-mute-button commandfor="vjs-4kthzEOq-0-popup" class="media-button media-mute-button" id="vjs-W_MfTVYB-0-4-trigger" @click.capture="pressHotkey($event, 'm')" @keydown.enter.capture="pressHotkey($event, 'm')" @keyup.space.capture="pressHotkey($event, 'm')">
<media-icon family="neutral" name="volume-off" class="media-button-icon media-mute-button-off-icon">
</media-icon>
<media-icon family="neutral" name="volume-low" class="media-button-icon media-mute-button-low-icon">
</media-icon>
<media-icon family="neutral" name="volume-high" class="media-button-icon media-mute-button-high-icon">
</media-icon>
</media-mute-button>
<media-tooltip trigger="vjs-W_MfTVYB-0-4-trigger" :delay="0" sticky side="top" class="media-popup media-popup-safe-area media-popup-transition media-popup-surface media-tooltip">
<media-tooltip-label>
</media-tooltip-label>
<media-tooltip-shortcut class="media-tooltip-shortcut">
</media-tooltip-shortcut>
</media-tooltip>
<media-volume-popover open-on-hover :delay="200" :close-delay="100" side="left" boundary="viewport" class="media-popup media-popup-safe-area media-popup-transition media-popup-surface media-volume-popover" id="vjs-4kthzEOq-0-popup">
<media-volume-slider class="media-slider media-volume-slider" thumb-alignment="edge" orientation="horizontal">
<media-slider-track class="media-slider-track">
<media-slider-fill class="media-slider-fill">
</media-slider-fill>
</media-slider-track>
<media-slider-thumb class="media-slider-thumb media-volume-slider-thumb">
</media-slider-thumb>
</media-volume-slider>
</media-volume-popover>
<!-- i18n-ignore -->
<button type="button" commandfor="player-settings-menu" class="media-button media-settings-menu-trigger audio-controls-settings-button" id="vjs-audio-settings-trigger">
<media-icon family="neutral" name="gear" class="media-button-icon-base media-settings-menu-trigger-icon">
</media-icon>
<media-text class="media-settings-menu-trigger-label" token="menu.settings">Settings</media-text>
</button>
<!-- i18n-ignore -->
<media-tooltip trigger="vjs-audio-settings-trigger" boundary="viewport" side="top" class="media-popup media-popup-safe-area media-popup-transition media-popup-surface media-tooltip">
<media-text token="menu.settings">Settings</media-text>
</media-tooltip>
<slot name="settings" />
</media-controls-group>
</media-tooltip-group>
</media-controls-content>
</media-controls>
</div>
<media-hotkey keys="Space" action="togglePaused">
</media-hotkey>
<media-hotkey keys="k" action="togglePaused">
</media-hotkey>
<media-hotkey keys="F13" action="volumeStep" :value="0">
</media-hotkey>
<media-hotkey keys="m" action="toggleMuted">
</media-hotkey>
<media-hotkey keys="ArrowRight" action="seekStep">
</media-hotkey>
<media-hotkey keys="ArrowLeft" action="seekStep">
</media-hotkey>
<media-hotkey keys="ArrowUp" action="volumeStep">
</media-hotkey>
<media-hotkey keys="ArrowDown" action="volumeStep">
</media-hotkey>
<media-hotkey keys="0-9" action="seekToPercent">
</media-hotkey>
<media-hotkey keys="Home" action="seekToPercent" :value="0">
</media-hotkey>
<media-hotkey keys="End" action="seekToPercent" :value="100">
</media-hotkey>
<media-hotkey keys="&gt;" action="speedUp">
</media-hotkey>
<media-hotkey keys="&lt;" action="speedDown">
</media-hotkey>
<media-gesture type="doubletap" action="seekStep" :value="-10" region="left">
</media-gesture>
<media-gesture type="doubletap" action="seekStep" :value="10" region="right">
</media-gesture>
<media-status-announcer class="media-status-announcer">
</media-status-announcer>
<div class="audio-status-indicators">
<media-volume-indicator class="media-indicator media-volume-indicator">
<media-volume-indicator-fill class="media-indicator-content media-volume-indicator-fill">
<media-icon family="neutral" name="volume-high" class="media-volume-indicator-high-icon">
</media-icon>
<media-icon family="neutral" name="volume-low" class="media-volume-indicator-low-icon">
</media-icon>
<media-icon family="neutral" name="volume-off" class="media-volume-indicator-off-icon">
</media-icon>
<media-volume-indicator-value class="media-volume-indicator-value">
</media-volume-indicator-value>
</media-volume-indicator-fill>
</media-volume-indicator>
<media-seek-indicator class="media-seek-indicator">
<media-icon family="neutral" name="chevron" class="media-seek-indicator-icon">
</media-icon>
<media-seek-indicator-value class="media-seek-indicator-value">
</media-seek-indicator-value>
</media-seek-indicator>
<media-status-indicator actions="togglePaused" class="media-playback-status-indicator">
<media-icon family="neutral" name="play" class="media-playback-status-indicator-play-icon">
</media-icon>
<media-icon family="neutral" name="pause" class="media-playback-status-indicator-pause-icon">
</media-icon>
</media-status-indicator>
<slot name="indicators" />
</div>
</media-container>
</template>

<script setup lang="ts">
import { pressHotkey } from "./shared/ui.ts";

defineSlots<{
  default?(): unknown;
  settings?(): unknown;
  indicators?(): unknown;
  "time-slider"?(): unknown;
}>();
</script>

<style src="./shared/skin.css"></style>

<style>
@layer base.theme, base.preset, base.preferences, components, utilities;

@layer base.preset {
  .media-skin:is([data-preset="audio"], [data-preset="live-audio"]) {
    --media-background: var(--surfacePrimary);
    --media-foreground: var(--textPrimary);
    --media-controls: #ffffff80;
    --media-controls-foreground: var(--media-foreground);
    --media-popover: var(--media-controls);
    --media-popover-foreground: var(--media-foreground);
    --media-muted: var(--surfaceSecondary);
    --media-surface-border: #0000000d;
    --media-primary: var(--media-accent-color, var(--media-foreground));
    --media-border: #0000001a;
    --media-ring: var(--media-foreground);
    --media-default-accent-color: #000;
    --media-default-accent-text-color: #fff;
    --media-internal-accent-text-fallback: #fff;
    --media-popover-boundary-offset: calc(var(--media-spacing) * 2);
    --media-popover-side-offset: calc(var(--media-spacing) * 3);
    --media-slider-preview-label-offset: calc(var(--media-spacing) * 10);
  }

  @supports (color: light-dark(red, red)) {
    .media-skin:is([data-preset="audio"], [data-preset="live-audio"]) {
      --media-controls: light-dark(oklch(100% 0 0 / 0.5), oklch(0% 0 0 / 0.4));
      --media-border: light-dark(oklch(0% 0 0 / 0.1), oklch(100% 0 0 / 0.1));
      --media-default-accent-color: light-dark(oklch(0% 0 0), oklch(100% 0 0));
      --media-default-accent-text-color: light-dark(
        oklch(100% 0 0),
        oklch(0% 0 0)
      );
      --media-internal-accent-text-fallback: light-dark(
        oklch(100% 0 0),
        oklch(0% 0 0)
      );
    }
  }

  .media-skin:is(
    [data-preset="audio"],
    [data-preset="live-audio"]
  )[data-theme="neutral"] {
    --media-controls: var(--media-background);
    --media-popover: var(--media-background);
    --media-controls-radius: calc(var(--media-spacing) * 3.5);
    --media-popover-boundary-offset: calc(var(--media-spacing) * 3);
  }

  @media (prefers-reduced-transparency: reduce), (prefers-contrast: more) {
    .media-skin:is([data-preset="audio"], [data-preset="live-audio"]) {
      --media-controls: var(--media-background);
      --media-surface-border: #0000000d;
    }

    @supports (color: light-dark(red, red)) {
      .media-skin:is([data-preset="audio"], [data-preset="live-audio"]) {
        --media-surface-border: light-dark(oklch(0% 0 0 / 0.05), #0000);
      }
    }
  }

  .media-skin[data-preset="audio"] {
    --media-indicator-gradient: none;
  }
}

@layer components {
  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-dialog-actions {
    gap: calc(var(--media-spacing) * 2);
    flex-shrink: 0;
    display: flex;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-dialog-backdrop {
    display: none;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-dialog-close {
    height: var(--media-control-size);
    width: auto;
    padding-inline: calc(var(--media-spacing) * 3);
    flex: none;
    font-weight: 500;
    background-color: var(--media-primary) !important;
    color: var(--media-primary-foreground) !important;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-dialog-content {
    align-items: center;
    gap: calc(var(--media-spacing) * 2);
    flex-direction: row;
    flex: 1;
    min-height: 0;
    display: flex;
    overflow: visible;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-dialog-description {
    overflow-wrap: anywhere;
    opacity: 0.7;
    margin: 0;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-dialog-popup {
    z-index: 50;
    align-items: center;
    gap: calc(var(--media-spacing) * 4);
    background-color: var(--media-background);
    width: 100%;
    height: 100%;
    max-height: none;
    padding-inline: calc(var(--media-spacing) * 3);
    color: var(--media-controls-foreground);
    -webkit-backdrop-filter: var(--media-backdrop-filter-dialog);
    backdrop-filter: var(--media-backdrop-filter-dialog);
    transition-property: opacity, filter, scale;
    transition-duration: var(--media-duration-slower);
    border-radius: 9999px;
    outline-style: none;
    flex-direction: row;
    padding-block: 0;
    transition-timing-function: cubic-bezier(0, 0, 0.2, 1);
    display: flex;
    position: absolute;
    inset: 0;
    translate: none;
  }

  @media (forced-colors: active) {
    :where(.media-skin[data-theme="neutral"][data-preset="audio"])
      .audio-dialog-popup {
      outline-offset: 2px;
      outline: 2px solid #0000;
    }
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-dialog-popup:not([data-open]) {
    display: none;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-dialog-popup:is([data-starting-style], [data-ending-style]) {
    scale: var(--media-hidden-popup-scale) var(--media-hidden-popup-scale);
    opacity: 0;
    filter: blur(var(--media-hidden-popup-blur));
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-dialog-title {
    font-size: calc(var(--media-spacing) * 3.25);
    margin: 0;
    font-weight: 600;
    line-height: 1.25;
  }

  :where(.media-skin[data-theme="neutral"]) .media-popup-surface {
    background-color: var(--media-popover);
    color: var(--media-popover-foreground);
    box-shadow:
      0 0 0 1px var(--media-surface-border, var(--media-border)),
      var(--media-shadow-surface);
    -webkit-backdrop-filter: var(--media-backdrop-filter-surface);
    backdrop-filter: var(--media-backdrop-filter-surface);
  }

  :where(.media-skin[data-theme="neutral"])
    .media-volume-popover[data-side="left"] {
    background-image: linear-gradient(
      to left,
      var(--media-controls) 80%,
      transparent 100%
    );
    --media-popover-side-offset: 0rem;
    border-style: solid;
    border-width: 0;
    border-radius: 0;
    padding-block: 0;
    padding-inline-start: calc(var(--media-spacing) * 16);
    padding-inline-end: calc(var(--media-spacing) * 2);
    box-shadow: none !important;
    -webkit-backdrop-filter: none !important;
    backdrop-filter: none !important;
    background-color: #0000 !important;
  }

  :where(.media-skin[data-theme="neutral"])
    .media-volume-popover[data-side="right"] {
    padding: 0;
    padding-inline: calc(var(--media-spacing) * 3);
    --media-popover-side-offset: 0rem;
    border-radius: 0;
    box-shadow: none !important;
    -webkit-backdrop-filter: none !important;
    backdrop-filter: none !important;
    background-color: #0000 !important;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-play-button {
    display: inline-flex;
    position: relative;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-play-button-buffering-indicator {
    z-index: 20;
    border-radius: var(--media-control-radius);
    color: inherit !important;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-play-button-buffering-indicator:before {
    content: "";
    display: none;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-play-button-buffering-indicator[data-visible] {
    background-color: var(--media-controls);
  }

  :where(.media-skin[data-theme="neutral"]) .media-playback-rate-button {
    font-variant-numeric: tabular-nums;
    font-size: min(1em, calc(4em / (var(--media-playback-rate-length, 3) + 1)));
  }

  :where(.media-skin[data-theme="neutral"]) .media-playback-rate-button:after {
    text-align: center;
    white-space: nowrap;
    content: attr(data-rate) "×";
    width: 80%;
    min-width: 0;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .media-popup-surface {
    background-color: var(--media-popover);
    color: var(--media-popover-foreground);
    box-shadow:
      0 0 0 1px var(--media-surface-border, var(--media-border)),
      var(--media-shadow-surface);
    -webkit-backdrop-filter: var(--media-backdrop-filter-surface);
    backdrop-filter: var(--media-backdrop-filter-surface);
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-settings-menu-popup {
    min-width: 0 !important;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    :where(.media-slider):has(:focus-visible)
    .media-slider-preview-content,
  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    :where(.media-slider-preview)[data-pointing]
    .media-slider-preview-content {
    opacity: 1;
    filter: none;
    scale: 1;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-time-slider-preview-content {
    bottom: calc(100% + var(--media-slider-preview-label-offset));
    left: var(--media-preview-left, var(--media-slider-pointer));
    font-variant-numeric: tabular-nums;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-time-slider-thumb {
    opacity: 0;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-time-slider-thumb[data-interactive] {
    opacity: 1;
  }

  @media (pointer: fine) {
    @media (hover: hover) {
      :where(
          :where(.media-skin[data-theme="neutral"][data-preset="audio"])
            .media-slider
        ):hover
        .audio-time-slider-thumb {
        opacity: 1;
        scale: 1;
      }
    }
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-time-slider-value {
    font-variant-numeric: tabular-nums;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .media-tooltip {
    border-radius: var(--media-control-radius);
    padding-inline: calc(var(--media-spacing) * 2);
    padding-block: var(--media-spacing);
    font-size: calc(var(--media-spacing) * 3.25);
    white-space: nowrap;
    --media-popup-side-offset: var(--media-tooltip-side-offset);
    box-shadow:
      0 0 #0000,
      0 0 #0000,
      0 0 #0000,
      0 0 #0000,
      var(--media-shadow-tooltip) !important;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-controls-bar {
    width: 100%;
    border-radius: var(--borderRadius);
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-controls-content {
    z-index: 20;
    align-items: center;
    gap: calc(var(--media-spacing) * 2);
    border-radius: var(--media-controls-radius);
    background-color: var(--media-controls);
    padding: var(--media-spacing);
    color: var(--media-controls-foreground);
    box-shadow:
      0 0 #0000,
      0 0 #0000,
      0 0 #0000,
      0 0 #0000,
      0 0 0 1px var(--media-border);
    text-shadow: 0 1px 0 var(--media-shadow-current-color);
    display: flex;
    position: relative;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-controls-content:where(:dir(rtl), [dir="rtl"], [dir="rtl"] *) {
    flex-direction: row-reverse;
  }

  @media (width <= 768px) {
    :where(.media-skin[data-theme="neutral"][data-preset="audio"])
      .audio-controls-content {
      --media-control-size: calc(var(--media-spacing) * 11.4);
      --media-icon-size: calc(var(--media-spacing) * 5.4);
      padding: calc(var(--media-spacing) * 1.4);
      border-radius: 0;
      backdrop-filter: var(--panel-blur);
    }
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-controls-end {
    align-items: center;
    gap: 1px;
    display: flex;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-controls-end:where(:dir(rtl), [dir="rtl"], [dir="rtl"] *) {
    flex-direction: row-reverse;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-controls-start {
    align-items: center;
    gap: 1px;
    display: flex;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-controls-start:where(:dir(rtl), [dir="rtl"], [dir="rtl"] *) {
    flex-direction: row-reverse;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-time-slider-group {
    align-items: center;
    gap: calc(var(--media-spacing) * 3);
    flex-direction: row-reverse;
    flex: 1;
    min-width: 0;
    display: flex;
    container: audio-time-controls / inline-size;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-time-slider-group:where(:dir(rtl), [dir="rtl"], [dir="rtl"] *) {
    flex-direction: row;
  }

  @container media-root (width >= 42rem) {
    :where(.media-skin[data-theme="neutral"][data-preset="audio"])
      .audio-time-slider-group {
      flex-direction: row;
    }

    :where(.media-skin[data-theme="neutral"][data-preset="audio"])
      .audio-time-slider-group:where(:dir(rtl), [dir="rtl"], [dir="rtl"] *) {
      flex-direction: row-reverse;
    }
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .media-time-group {
    align-items: center;
    gap: var(--media-spacing);
    display: flex;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"]) .audio-skin,
  :where(.media-skin[data-theme="neutral"][data-preset="audio"]).audio-skin {
    background-color: #0000 !important;
    overflow: visible !important;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-skin:after,
  :where(
    .media-skin[data-theme="neutral"][data-preset="audio"]
  ).audio-skin:after {
    content: "";
    display: none;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-status-indicators {
    pointer-events: none;
    z-index: 2;
    color: var(--media-controls-foreground);
    grid-template-columns: repeat(3, minmax(0, 1fr));
    place-items: center;
    display: grid;
    position: absolute;
    inset: 0;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="audio"])
    .audio-status-indicators
    :is(
      .media-seek-indicator,
      .media-playback-status-indicator,
      .media-indicator-content
    ) {
    border-radius: var(--media-control-radius);
    background-color: transparent;
  }
}

@layer utilities;
</style>
