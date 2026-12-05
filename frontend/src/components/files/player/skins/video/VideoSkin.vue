<template>
<media-container class="media-skin media-container video-skin vjs-skin-host" data-theme="neutral" data-preset="video">
<slot />
<media-poster class="media-poster">
<slot name="poster">
<img alt="" decoding="async" class="media-poster-image">
</slot>
</media-poster>
<media-error-dialog class="media-dialog-root">
<media-dialog-backdrop data-interactive class="media-dialog-backdrop">
</media-dialog-backdrop>
<media-dialog-popup data-interactive class="media-dialog-popup">
<div class="media-dialog-content">
<media-dialog-title class="media-dialog-title">
</media-dialog-title>
<media-dialog-description class="media-dialog-description">
</media-dialog-description>
</div>
<div class="media-dialog-actions">
<media-dialog-close class="media-button media-dialog-close">
</media-dialog-close>
</div>
</media-dialog-popup>
</media-error-dialog>
<media-title class="media-title">
</media-title>
<media-controls>
<media-buffering-indicator class="video-controls-center-buffering">
<media-controls-group class="video-controls-center video-controls-compact-center">
<media-play-button class="media-button media-play-button video-controls-center-button video-controls-center-play" @click.capture="pressHotkey($event, 'k')" @keydown.enter.capture="pressHotkey($event, 'k')" @keyup.space.capture="pressHotkey($event, 'k')">
<media-icon family="neutral" name="restart" class="media-button-icon media-play-button-restart-icon video-controls-center-play-icon">
</media-icon>
<media-icon family="neutral" name="play" class="media-button-icon media-play-button-play-icon video-controls-center-play-icon">
</media-icon>
<media-icon family="neutral" name="pause" class="media-button-icon media-play-button-pause-icon video-controls-center-play-icon">
</media-icon>
</media-play-button>
</media-controls-group>
</media-buffering-indicator>
<media-controls-backdrop class="video-controls-backdrop video-controls-compact-backdrop">
</media-controls-backdrop>
<media-controls-content class="video-controls video-controls-content video-controls-wrap">
<media-tooltip-group>
<media-controls-group class="video-controls-start">
<media-seek-button :seconds="-10" class="media-button media-seek-button" id="vjs-seek-back-trigger" @click.capture="pressHotkey($event, 'ArrowLeft')" @keydown.enter.capture="pressHotkey($event, 'ArrowLeft')" @keyup.space.capture="pressHotkey($event, 'ArrowLeft')">
<div class="media-seek-button-content">
<media-icon family="neutral" name="seek" class="media-button-icon media-seek-button-backward-icon">
</media-icon>
<span class="media-seek-button-label media-seek-button-backward-label">10</span>
</div>
</media-seek-button>
<media-tooltip trigger="vjs-seek-back-trigger" side="top" class="media-popup media-popup-safe-area media-popup-transition media-popup-surface media-tooltip">
<media-tooltip-label>
</media-tooltip-label>
<media-tooltip-shortcut class="media-tooltip-shortcut">
</media-tooltip-shortcut>
</media-tooltip>
<media-play-button class="media-button media-play-button video-controls-play-button" id="vjs-_OARb-OU-0-trigger" @click.capture="pressHotkey($event, 'k')" @keydown.enter.capture="pressHotkey($event, 'k')" @keyup.space.capture="pressHotkey($event, 'k')">
<media-icon family="neutral" name="restart" class="media-button-icon media-play-button-restart-icon">
</media-icon>
<media-icon family="neutral" name="play" class="media-button-icon media-play-button-play-icon">
</media-icon>
<media-icon family="neutral" name="pause" class="media-button-icon media-play-button-pause-icon">
</media-icon>
</media-play-button>
<media-tooltip trigger="vjs-_OARb-OU-0-trigger" side="top" class="media-popup media-popup-safe-area media-popup-transition media-popup-surface media-tooltip">
<media-tooltip-label>
</media-tooltip-label>
<media-tooltip-shortcut class="media-tooltip-shortcut">
</media-tooltip-shortcut>
</media-tooltip>
<media-seek-button :seconds="10" class="media-button media-seek-button" id="vjs-seek-forward-trigger" @click.capture="pressHotkey($event, 'ArrowRight')" @keydown.enter.capture="pressHotkey($event, 'ArrowRight')" @keyup.space.capture="pressHotkey($event, 'ArrowRight')">
<div class="media-seek-button-content">
<media-icon family="neutral" name="seek" class="media-button-icon">
</media-icon>
<span class="media-seek-button-label media-seek-button-forward-label">10</span>
</div>
</media-seek-button>
<media-tooltip trigger="vjs-seek-forward-trigger" side="top" class="media-popup media-popup-safe-area media-popup-transition media-popup-surface media-tooltip">
<media-tooltip-label>
</media-tooltip-label>
<media-tooltip-shortcut class="media-tooltip-shortcut">
</media-tooltip-shortcut>
</media-tooltip>
<media-mute-button commandfor="vjs-j0SgKLtw-0-popup" class="media-button media-mute-button video-controls-volume-button" id="vjs-_OARb-OU-0-2-trigger" @click.capture="pressHotkey($event, 'm')" @keydown.enter.capture="pressHotkey($event, 'm')" @keyup.space.capture="pressHotkey($event, 'm')">
<media-icon family="neutral" name="volume-off" class="media-button-icon media-mute-button-off-icon">
</media-icon>
<media-icon family="neutral" name="volume-low" class="media-button-icon media-mute-button-low-icon">
</media-icon>
<media-icon family="neutral" name="volume-high" class="media-button-icon media-mute-button-high-icon">
</media-icon>
</media-mute-button>
<media-tooltip trigger="vjs-_OARb-OU-0-2-trigger" :delay="0" sticky side="top" class="media-popup media-popup-safe-area media-popup-transition media-popup-surface media-tooltip">
<media-tooltip-label>
</media-tooltip-label>
<media-tooltip-shortcut class="media-tooltip-shortcut">
</media-tooltip-shortcut>
</media-tooltip>
<media-volume-popover open-on-hover :delay="200" :close-delay="100" side="right" class="media-popup media-popup-safe-area media-popup-transition media-popup-surface media-volume-popover" id="vjs-j0SgKLtw-0-popup">
<media-volume-slider class="media-slider media-volume-slider" thumb-alignment="edge" orientation="horizontal">
<media-slider-track class="media-slider-track">
<media-slider-fill class="media-slider-fill">
</media-slider-fill>
</media-slider-track>
<media-slider-thumb class="media-slider-thumb media-volume-slider-thumb">
</media-slider-thumb>
</media-volume-slider>
</media-volume-popover>
<media-time-group class="media-time-group video-controls-time">
<media-time class="media-time-toggle" type="current" toggle>
</media-time>
<media-time-separator class="media-time-separator">
</media-time-separator>
<media-time class="media-time-duration-value" type="duration">
</media-time>
</media-time-group>
</media-controls-group>
<media-controls-group class="video-time-slider-group">
<slot name="time-slider" />
</media-controls-group>
<media-controls-group class="video-controls-end">
<media-captions-button class="media-button media-captions-button video-controls-captions-button" id="vjs-_OARb-OU-0-3-trigger" @click.capture="pressHotkey($event, 'c')" @keydown.enter.capture="pressHotkey($event, 'c')" @keyup.space.capture="pressHotkey($event, 'c')">
<media-icon family="neutral" name="captions-off" class="media-button-icon media-captions-button-off-icon">
</media-icon>
<media-icon family="neutral" name="captions-on" class="media-button-icon media-captions-button-on-icon">
</media-icon>
</media-captions-button>
<media-tooltip trigger="vjs-_OARb-OU-0-3-trigger" side="top" class="media-popup media-popup-safe-area media-popup-transition media-popup-surface media-tooltip">
<media-tooltip-label>
</media-tooltip-label>
<media-tooltip-shortcut class="media-tooltip-shortcut">
</media-tooltip-shortcut>
</media-tooltip>
<!-- i18n-ignore -->
<button type="button" commandfor="player-settings-menu" class="media-button media-settings-menu-trigger video-controls-settings-button" id="vjs-_OARb-OU-0-4-trigger">
<media-icon family="neutral" name="gear" class="media-button-icon-base media-settings-menu-trigger-icon">
</media-icon>
<media-text class="media-settings-menu-trigger-label" token="menu.settings">Settings</media-text>
</button>
<!-- i18n-ignore -->
<media-tooltip trigger="vjs-_OARb-OU-0-4-trigger" side="top" class="media-popup media-popup-safe-area media-popup-transition media-popup-surface media-tooltip">
<media-text token="menu.settings">Settings</media-text>
</media-tooltip>
<slot name="settings" />
<media-controls-group class="video-controls-trailing">
<media-pip-button class="media-button media-pip-button video-controls-pip-button" id="vjs-_OARb-OU-0-7-trigger" @click.capture="pressHotkey($event, 'i')" @keydown.enter.capture="pressHotkey($event, 'i')" @keyup.space.capture="pressHotkey($event, 'i')">
<media-icon family="neutral" name="pip-enter" class="media-button-icon media-pip-button-enter-icon">
</media-icon>
<media-icon family="neutral" name="pip-exit" class="media-button-icon media-pip-button-exit-icon">
</media-icon>
</media-pip-button>
<media-tooltip trigger="vjs-_OARb-OU-0-7-trigger" side="top" class="media-popup media-popup-safe-area media-popup-transition media-popup-surface media-tooltip">
<media-tooltip-label>
</media-tooltip-label>
<media-tooltip-shortcut class="media-tooltip-shortcut">
</media-tooltip-shortcut>
</media-tooltip>
<media-fullscreen-button class="media-button media-fullscreen-button video-controls-fullscreen-button" id="vjs-_OARb-OU-0-8-trigger" @click.capture="pressHotkey($event, 'f')" @keydown.enter.capture="pressHotkey($event, 'f')" @keyup.space.capture="pressHotkey($event, 'f')">
<media-icon family="neutral" name="fullscreen-enter" class="media-button-icon media-fullscreen-button-enter-icon">
</media-icon>
<media-icon family="neutral" name="fullscreen-exit" class="media-button-icon media-fullscreen-button-exit-icon">
</media-icon>
</media-fullscreen-button>
<media-tooltip trigger="vjs-_OARb-OU-0-8-trigger" side="top" class="media-popup media-popup-safe-area media-popup-transition media-popup-surface media-tooltip">
<media-tooltip-label>
</media-tooltip-label>
<media-tooltip-shortcut class="media-tooltip-shortcut">
</media-tooltip-shortcut>
</media-tooltip>
</media-controls-group>
</media-controls-group>
</media-tooltip-group>
</media-controls-content>
</media-controls>
<media-hotkey keys="Space" action="togglePaused">
</media-hotkey>
<media-hotkey keys="k" action="togglePaused">
</media-hotkey>
<media-hotkey keys="F13" action="volumeStep" :value="0">
</media-hotkey>
<media-hotkey keys="m" action="toggleMuted">
</media-hotkey>
<media-hotkey keys="ArrowRight" action="seekStep" :value="10">
</media-hotkey>
<media-hotkey keys="ArrowLeft" action="seekStep" :value="-10">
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
<media-hotkey keys="f" action="toggleFullscreen">
</media-hotkey>
<media-hotkey keys="c" action="toggleSubtitles">
</media-hotkey>
<media-hotkey keys="i" action="togglePictureInPicture">
</media-hotkey>
<media-gesture type="tap" action="togglePaused" pointer="mouse" region="center">
</media-gesture>
<media-gesture type="tap" action="toggleControls" pointer="touch">
</media-gesture>
<media-gesture type="doubletap" action="seekStep" :value="-10" region="left">
</media-gesture>
<media-gesture type="doubletap" action="togglePaused" region="center">
</media-gesture>
<media-gesture type="doubletap" action="seekStep" :value="10" region="right">
</media-gesture>
<media-status-announcer class="media-status-announcer">
</media-status-announcer>
<div class="video-status-indicators">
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
<media-status-indicator actions="toggleSubtitles,toggleFullscreen,togglePictureInPicture" class="media-indicator media-status-indicator">
<div class="media-indicator-content media-status-indicator-content">
<media-icon family="neutral" name="captions-on" class="media-status-indicator-captions-on-icon">
</media-icon>
<media-icon family="neutral" name="captions-off" class="media-status-indicator-captions-off-icon">
</media-icon>
<media-icon family="neutral" name="fullscreen-enter" class="media-status-indicator-fullscreen-enter-icon">
</media-icon>
<media-icon family="neutral" name="fullscreen-exit" class="media-status-indicator-fullscreen-exit-icon">
</media-icon>
<media-icon family="neutral" name="pip-enter" class="media-status-indicator-pip-enter-icon">
</media-icon>
<media-icon family="neutral" name="pip-exit" class="media-status-indicator-pip-exit-icon">
</media-icon>
<media-status-indicator-value class="media-status-indicator-value">
</media-status-indicator-value>
</div>
</media-status-indicator>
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
import { pressHotkey } from "../shared/ui.ts";
import { registerIcons } from "@videojs/html/icons/element/register";
import {
  captionsOffIcon,
  captionsOnIcon,
  fullscreenEnterIcon,
  fullscreenExitIcon,
  pipEnterIcon,
  pipExitIcon,
  qualityIcon,
} from "@videojs/html/icons/neutral";
import "@videojs/html/ui/poster";
import "@videojs/html/ui/title";
import "@videojs/html/ui/controls-backdrop";
import "@videojs/html/ui/pip-button";
import "@videojs/html/ui/fullscreen-button";
import "@videojs/html/ui/captions-button";
import "@videojs/html/ui/captions-radio-group";
import "@videojs/html/ui/status-indicator-value";

registerIcons("neutral", {
  "captions-off": captionsOffIcon,
  "captions-on": captionsOnIcon,
  "fullscreen-enter": fullscreenEnterIcon,
  "fullscreen-exit": fullscreenExitIcon,
  "pip-enter": pipEnterIcon,
  "pip-exit": pipExitIcon,
  quality: qualityIcon,
});

defineSlots<{
  default?(): unknown;
  settings?(): unknown;
  indicators?(): unknown;
  "time-slider"?(): unknown;
  poster?(): unknown;
  thumbnail?(): unknown;
}>();

</script>

<style src="../shared/skin.css"></style>
<style src="./skin.css"></style>
