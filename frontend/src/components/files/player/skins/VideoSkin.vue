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
<media-title class="media-title" :class="{ 'has-artwork': showArtwork }">
</media-title>
<div v-if="artist" class="media-artist" :class="{ 'has-artwork': showArtwork }">{{ artist }}</div>
<img v-if="showArtwork" :src="artwork" alt="" decoding="async" class="media-artwork" @error="artworkFailed = true">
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
<media-controls-group class="video-controls-queue">
<slot name="speed" />
<slot name="queue" />
</media-controls-group>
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
import { computed, ref, type VNode, watch } from "vue";
import { pressHotkey } from "./shared/ui.ts";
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

const props = defineProps<{ artist?: string; artwork?: string }>();

const artworkFailed = ref(false);
const showArtwork = computed(() => Boolean(props.artwork) && !artworkFailed.value);
watch(() => props.artwork, () => {
  artworkFailed.value = false;
});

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
  default?(): VNode[];
  settings?(): VNode[];
  speed?(): VNode[];
  queue?(): VNode[];
  indicators?(): VNode[];
  "time-slider"?(): VNode[];
  poster?(): VNode[];
  thumbnail?(): VNode[];
}>();

</script>

<style src="./shared/skin.css"></style>

<style>
@layer base.theme, base.preset, base.preferences, components, utilities;

@layer base.preset {
  .media-skin:is([data-preset="video"], [data-preset="live-video"]) {
    --media-frame-border: var(--media-border-color, #0000001a);
    --media-controls-gradient-height: max(40%, calc(var(--media-spacing) * 40));
    --media-controls-bottom-gradient-height: max(
      50%,
      calc(var(--media-spacing) * 60)
    );
    --media-caption-controls-y: calc(var(--media-spacing) * -15);
    --media-slider-preview-offset: calc(var(--media-spacing) * 9);
    --media-video-border-radius: 0;
  }

  @supports (color: color-mix(in oklab, red, red)) {
    .media-skin:is([data-preset="video"], [data-preset="live-video"]) {
      --media-controls-gradient: linear-gradient(
        to top,
        color-mix(in oklab, var(--media-backdrop) 60%, transparent),
        color-mix(in oklab, var(--media-backdrop) 50.7%, transparent) 25%,
        color-mix(in oklab, var(--media-backdrop) 30%, transparent) 50%,
        color-mix(in oklab, var(--media-backdrop) 9.3%, transparent) 75%,
        transparent
      );
      --media-controls-top-gradient: linear-gradient(
        to bottom,
        color-mix(in oklab, var(--media-backdrop) 55%, transparent),
        color-mix(in oklab, var(--media-backdrop) 46.48%, transparent) 25%,
        color-mix(in oklab, var(--media-backdrop) 27.5%, transparent) 50%,
        color-mix(in oklab, var(--media-backdrop) 8.53%, transparent) 75%,
        transparent
      );
      --media-thumbnail-gradient: linear-gradient(
        to top,
        color-mix(in oklab, var(--media-backdrop) 50%, transparent),
        color-mix(in oklab, var(--media-backdrop) 10%, transparent),
        transparent
      );
    }

    .media-skin:is(
      [data-preset="video"],
      [data-preset="live-video"]
    )[data-theme="neutral"] {
      --media-controls-gradient: linear-gradient(
        to top,
        color-mix(in oklab, var(--media-backdrop) 50%, transparent),
        color-mix(in oklab, var(--media-backdrop) 42.2%, transparent) 25%,
        color-mix(in oklab, var(--media-backdrop) 25%, transparent) 50%,
        color-mix(in oklab, var(--media-backdrop) 7.8%, transparent) 75%,
        transparent
      );
      --media-controls-top-gradient: linear-gradient(
        to bottom,
        color-mix(in oklab, var(--media-backdrop) 50%, transparent),
        color-mix(in oklab, var(--media-backdrop) 42.2%, transparent) 25%,
        color-mix(in oklab, var(--media-backdrop) 25%, transparent) 50%,
        color-mix(in oklab, var(--media-backdrop) 7.8%, transparent) 75%,
        transparent
      );
      --media-indicator-gradient: linear-gradient(
        to bottom,
        color-mix(in oklab, var(--media-backdrop) 35%, transparent),
        color-mix(in oklab, var(--media-backdrop) 20%, transparent)
          calc(var(--media-spacing) * 12),
        transparent
      );
    }
  }

  @supports (color: oklch(from red l c h)) and
    (background-image: linear-gradient(in oklab, red, red)) {
    .media-skin:is([data-preset="video"], [data-preset="live-video"]) {
      --media-controls-gradient: linear-gradient(
        to top in oklab,
        oklch(from var(--media-backdrop) l c h / 0.6),
        oklch(from var(--media-backdrop) l c h / 0.507) 25%,
        oklch(from var(--media-backdrop) l c h / 0.3) 50%,
        oklch(from var(--media-backdrop) l c h / 0.093) 75%,
        transparent
      );
      --media-controls-top-gradient: linear-gradient(
        to bottom in oklab,
        oklch(from var(--media-backdrop) l c h / 0.55),
        oklch(from var(--media-backdrop) l c h / 0.4647) 25%,
        oklch(from var(--media-backdrop) l c h / 0.275) 50%,
        oklch(from var(--media-backdrop) l c h / 0.0853) 75%,
        transparent
      );
    }
  }

  @supports (color: oklch(from red l c h)) {
    .media-skin:is([data-preset="video"], [data-preset="live-video"]) {
      --media-thumbnail-gradient: linear-gradient(
        to top,
        oklch(from var(--media-backdrop) l c h / 0.5),
        oklch(from var(--media-backdrop) l c h / 0.1),
        transparent
      );
    }
  }

  .media-skin:is(
    [data-preset="video"],
    [data-preset="live-video"]
  )[data-theme="neutral"] {
    --media-frame-border: var(--media-border-color, #00000026);
    --media-controls-gradient-height: 40%;
    --media-controls-bottom-gradient-height: max(
      40%,
      calc(var(--media-spacing) * 44)
    );
    --media-caption-controls-y: calc(var(--media-spacing) * -13);
    --media-slider-preview-offset: calc(var(--media-spacing) * 11);
  }

  .media-skin:is(
    [data-preset="video"],
    [data-preset="live-video"]
  )[data-theme="compat"] {
    --media-controls-gradient: linear-gradient(
      to top,
      #00000080,
      transparent 40% 60%,
      #0006
    );
    --media-caption-controls-y: calc(var(--media-spacing) * -17);
  }

  .media-skin:is(
    [data-preset="video"],
    [data-preset="live-video"]
  )[data-theme="scaffold"] {
    --media-caption-controls-y: calc(var(--media-spacing) * -19);
  }

  @supports (color: oklch(from red l c h)) and
    (background-image: linear-gradient(in oklab, red, red)) {
    .media-skin:is(
      [data-preset="video"],
      [data-preset="live-video"]
    )[data-theme="neutral"] {
      --media-controls-gradient: linear-gradient(
        to top in oklab,
        oklch(from var(--media-backdrop) l c h / 0.5),
        oklch(from var(--media-backdrop) l c h / 0.422) 25%,
        oklch(from var(--media-backdrop) l c h / 0.25) 50%,
        oklch(from var(--media-backdrop) l c h / 0.078) 75%,
        transparent
      );
      --media-controls-top-gradient: linear-gradient(
        to bottom in oklab,
        oklch(from var(--media-backdrop) l c h / 0.5),
        oklch(from var(--media-backdrop) l c h / 0.422) 25%,
        oklch(from var(--media-backdrop) l c h / 0.25) 50%,
        oklch(from var(--media-backdrop) l c h / 0.078) 75%,
        transparent
      );
    }
  }

  @supports (color: oklch(from red l c h)) {
    .media-skin:is(
      [data-preset="video"],
      [data-preset="live-video"]
    )[data-theme="neutral"] {
      --media-indicator-gradient: linear-gradient(
        to bottom,
        oklch(from var(--media-backdrop) l c h / 0.35),
        oklch(from var(--media-backdrop) l c h / 0.2)
          calc(var(--media-spacing) * 12),
        transparent
      );
    }
  }

  @supports (color: light-dark(red, red)) {
    .media-skin:is([data-preset="video"], [data-preset="live-video"]) {
      --media-frame-border: var(
        --media-border-color,
        light-dark(#0000001a, #ffffff26)
      );
    }

    .media-skin:is(
      [data-preset="video"],
      [data-preset="live-video"]
    )[data-theme="neutral"] {
      --media-frame-border: var(
        --media-border-color,
        light-dark(#00000026, #ffffff26)
      );
    }
  }
}

@layer components {
  :where(.media-skin[data-theme="neutral"]) {
    --media-caption-track-duration: var(--media-duration-controls);
    --media-caption-track-delay: 25ms;
    --media-caption-track-y: calc(var(--media-spacing) * -3);
  }

  :where(.media-skin)[data-controls-visible] {
    --media-caption-track-y: var(--media-caption-controls-y);
  }

  @container media-root (width < 42rem) {
    :where(.media-skin)[data-theme="default"][data-controls-visible]
      .media-captions-overlay {
      --media-caption-track-y: calc(var(--media-spacing) * -13);
    }

    :where(.media-skin)[data-theme="neutral"][data-controls-visible]
      .media-captions-overlay {
      --media-caption-track-y: calc(var(--media-spacing) * -16);
    }
  }

  :where(.media-skin[data-theme="neutral"]) .media-dialog-actions {
    gap: calc(var(--media-spacing) * 2);
    flex-shrink: 0;
    display: flex;
  }

  :where(.media-skin[data-theme="neutral"]) .media-dialog-backdrop {
    z-index: 40;
    border-radius: inherit;
    background-color: var(--media-backdrop);
    opacity: 1;
    -webkit-backdrop-filter: var(--media-backdrop-filter-dialog);
    backdrop-filter: var(--media-backdrop-filter-dialog);
    transition-property: opacity;
    transition-delay: var(--media-delay-dialog);
    transition-duration: var(--media-duration-dialog);
    transition-timing-function: cubic-bezier(0, 0, 0.2, 1);
    position: absolute;
    inset: 0;
  }

  @supports (color: color-mix(in lab, red, red)) {
    :where(.media-skin[data-theme="neutral"]) .media-dialog-backdrop {
      background-color: color-mix(
        in oklab,
        var(--media-backdrop) 20%,
        transparent
      );
    }
  }

  :where(.media-skin[data-theme="neutral"])
    .media-dialog-backdrop:not([data-open]) {
    display: none;
  }

  :where(.media-skin[data-theme="neutral"])
    .media-dialog-backdrop[data-ending-style] {
    transition-delay: 0s;
    transition-duration: var(--media-duration-instant);
  }

  :where(.media-skin[data-theme="neutral"])
    .media-dialog-backdrop[data-scope="document"] {
    border-radius: 0;
    position: fixed;
  }

  :where(.media-skin[data-theme="neutral"])
    .media-dialog-backdrop:is([data-starting-style], [data-ending-style]) {
    opacity: 0;
  }

  :where(.media-skin[data-theme="neutral"]) .media-dialog-close {
    height: var(--media-control-size);
    width: 100%;
    padding-inline: calc(var(--media-spacing) * 4);
    padding-block: calc(var(--media-spacing) * 2);
    flex: 1;
    font-weight: 500;
    background-color: var(--media-primary) !important;
    color: var(--media-primary-foreground) !important;
  }

  :where(.media-skin[data-theme="neutral"]) .media-dialog-content {
    gap: calc(var(--media-spacing) * 2);
    min-height: 0;
    padding-block: calc(var(--media-spacing) * 1.5);
    flex-direction: column;
    display: flex;
    overflow-y: auto;
  }

  :where(.media-skin[data-theme="neutral"]) .media-dialog-description {
    overflow-wrap: anywhere;
    opacity: 0.7;
    margin: 0;
  }

  :where(.media-skin[data-theme="neutral"]) .media-dialog-popup {
    z-index: 50;
    max-height: calc(100% - 0.5rem);
    width: var(--media-dialog-width);
    max-width: var(--media-dialog-max-width);
    gap: calc(var(--media-spacing) * 3);
    border-radius: var(--media-dialog-radius);
    padding: calc(var(--media-spacing) * 4);
    color: var(--media-popover-foreground);
    transition-property: opacity, scale;
    transition-delay: var(--media-delay-dialog);
    transition-duration: var(--media-duration-dialog);
    text-shadow: var(--media-text-shadow-dialog);
    outline-style: none;
    flex-direction: column;
    transition-timing-function: cubic-bezier(0, 0, 0.2, 1);
    display: flex;
    position: absolute;
    top: 50%;
    left: 50%;
    translate: -50% -50%;
  }

  @media (forced-colors: active) {
    :where(.media-skin[data-theme="neutral"]) .media-dialog-popup {
      outline-offset: 2px;
      outline: 2px solid #0000;
    }
  }

  :where(.media-skin[data-theme="neutral"])
    .media-dialog-popup:not([data-open]) {
    display: none;
  }

  :where(.media-skin[data-theme="neutral"])
    .media-dialog-popup[data-ending-style] {
    transition-delay: 0s;
    transition-duration: var(--media-duration-instant);
  }

  :where(.media-skin[data-theme="neutral"])
    .media-dialog-popup[data-scope="document"] {
    max-height: calc(100dvh - 1rem);
    position: fixed;
  }

  :where(.media-skin[data-theme="neutral"])
    .media-dialog-popup:is([data-starting-style], [data-ending-style]) {
    scale: var(--media-hidden-popup-scale) var(--media-hidden-popup-scale);
    opacity: 0;
  }

  :where(.media-skin[data-theme="neutral"]) .media-dialog-title {
    font-size: calc(var(--media-spacing) * 3.75);
    margin: 0;
    font-weight: 600;
    line-height: 1.25;
  }

  .media-poster > img {
    border-radius: inherit;
    object-fit: var(--media-object-fit, contain);
    object-position: var(--media-object-position, center);
    width: 100%;
    position: absolute;
    inset: 0;
    height: 100% !important;
  }

  .media-slider-thumbnail > img {
    transition-property: opacity;
    transition-duration: var(--media-duration);
    transition-timing-function: cubic-bezier(0, 0, 0.2, 1);
    display: block;
  }

  .media-slider-thumbnail[data-loading] > img {
    opacity: 0;
  }

  .media-poster > img:not([src]):not([srcset]) {
    visibility: hidden;
  }

  :where(.media-skin[data-theme="neutral"]) .media-poster {
    pointer-events: none;
    border-radius: inherit;
    width: 100%;
    height: 100%;
    transition-property: opacity;
    transition-timing-function: cubic-bezier(0.4, 0, 0.2, 1);
    transition-duration: var(--media-duration-slower);
    position: absolute;
    inset: 0;
  }

  :where(.media-skin[data-theme="neutral"]) .media-poster:not([data-visible]) {
    opacity: 0;
  }

  :where(.media-skin[data-theme="neutral"]) .media-poster-image {
    border-radius: inherit;
    object-fit: var(--media-object-fit, contain);
    object-position: var(--media-object-position, center);
    width: 100%;
    height: 100%;
    position: absolute;
    inset: 0;
  }

  :where(.media-skin[data-theme="neutral"])
    .media-poster-image:not([src]):not([srcset]) {
    visibility: hidden;
  }

  :where(.media-skin[data-theme="neutral"]) .media-title {
    pointer-events: none;
    isolation: isolate;
    z-index: 2;
    transform-origin: top;
    text-overflow: ellipsis;
    white-space: nowrap;
    padding-inline: calc(var(--media-spacing) * 4);
    padding-top: calc(var(--media-spacing) * 3.5);
    font-size: calc(var(--media-spacing) * 4);
    line-height: calc(var(--media-spacing) * 5);
    letter-spacing: -0.0125em;
    color: var(--media-controls-foreground);
    transition-property: filter, opacity, translate;
    transition-duration: calc(var(--media-duration-controls) / 2);
    text-shadow: 0 1px 0 var(--media-shadow-current-color);
    font-weight: 400;
    transition-timing-function: cubic-bezier(0, 0, 0.2, 1);
    position: absolute;
    inset: 0;
    overflow: hidden;
  }

  :where(.media-skin[data-theme="neutral"]) .media-title:not([data-visible]) {
    translate: 0
      calc(min(var(--media-hidden-offset), var(--media-control-size)) * -1);
    opacity: 0;
    transition-duration: var(--media-duration-controls);
  }

  :where(.media-skin[data-theme="neutral"]) .media-title:before {
    z-index: -1;
    height: var(--media-controls-gradient-height);
    content: "";
    background-image: var(--media-controls-top-gradient);
    inset-inline: 0;
    position: absolute;
    top: 0;
  }

  @media (pointer: fine) {
    :where(.media-skin[data-theme="neutral"]) .media-title:not([data-visible]) {
      filter: blur(var(--media-hidden-blur));
    }
  }

  @container media-root (width < 15rem) {
    :where(.media-skin[data-theme="neutral"]) .media-title {
      display: none;
    }
  }

  @container media-root (width >= 28rem) {
    :where(.media-skin[data-theme="neutral"]) .media-title {
      padding-inline: calc(var(--media-spacing) * 6);
      padding-top: calc(var(--media-spacing) * 5);
    }
  }

  :where(.media-skin[data-theme="neutral"]) .media-artist {
    pointer-events: none;
    z-index: 2;
    position: absolute;
    inset-inline: 0;
    top: calc(var(--media-spacing) * 8.5);
    overflow: hidden;
    padding-inline: calc(var(--media-spacing) * 4);
    font-size: calc(var(--media-spacing) * 3.25);
    line-height: calc(var(--media-spacing) * 4);
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--media-controls-foreground);
    opacity: 0.75;
    text-shadow: 0 1px 0 var(--media-shadow-current-color);
    transition-property: filter, opacity, translate;
    transition-duration: calc(var(--media-duration-controls) / 2);
    transition-timing-function: cubic-bezier(0, 0, 0.2, 1);
  }

  :where(.media-skin[data-theme="neutral"]) .media-title:not([data-visible]) + .media-artist {
    translate: 0
      calc(min(var(--media-hidden-offset), var(--media-control-size)) * -1);
    opacity: 0;
    transition-duration: var(--media-duration-controls);
  }

  @media (pointer: fine) {
    :where(.media-skin[data-theme="neutral"]) .media-title:not([data-visible]) + .media-artist {
      filter: blur(var(--media-hidden-blur));
    }
  }

  @container media-root (width < 15rem) {
    :where(.media-skin[data-theme="neutral"]) .media-artist {
      display: none;
    }
  }

  @container media-root (width >= 28rem) {
    :where(.media-skin[data-theme="neutral"]) .media-artist {
      top: calc(var(--media-spacing) * 10);
      padding-inline: calc(var(--media-spacing) * 6);
    }
  }

  :where(.media-skin[data-theme="neutral"]) .media-artwork {
    pointer-events: none;
    z-index: 2;
    position: absolute;
    inset-inline-start: calc(var(--media-spacing) * 1.5);
    top: calc(var(--media-spacing) * 2);
    width: calc(var(--media-spacing) * 9);
    height: calc(var(--media-spacing) * 9);
    object-fit: cover;
    border-radius: calc(var(--media-spacing) * 1);
    transition-property: filter, opacity, translate;
    transition-duration: calc(var(--media-duration-controls) / 2);
    transition-timing-function: cubic-bezier(0, 0, 0.2, 1);
  }

  :where(.media-skin[data-theme="neutral"]) .media-title.has-artwork,
  :where(.media-skin[data-theme="neutral"]) .media-artist.has-artwork {
    padding-inline-start: calc(var(--media-spacing) * 12.5);
  }

  :where(.media-skin[data-theme="neutral"]) .media-title.has-artwork {
    padding-top: calc(var(--media-spacing) * 4);
  }

  :where(.media-skin[data-theme="neutral"]) .media-title.has-artwork:has(+ .media-artist) {
    padding-top: calc(var(--media-spacing) * 2);
  }

  :where(.media-skin[data-theme="neutral"]) .media-artist.has-artwork {
    top: calc(var(--media-spacing) * 7);
  }

  :where(.media-skin[data-theme="neutral"]) .media-title:not([data-visible]) ~ .media-artwork {
    translate: 0
      calc(min(var(--media-hidden-offset), var(--media-control-size)) * -1);
    opacity: 0;
    transition-duration: var(--media-duration-controls);
  }

  @media (pointer: fine) {
    :where(.media-skin[data-theme="neutral"]) .media-title:not([data-visible]) ~ .media-artwork {
      filter: blur(var(--media-hidden-blur));
    }
  }

  @container media-root (width < 15rem) {
    :where(.media-skin[data-theme="neutral"]) .media-artwork {
      display: none;
    }
  }

  @container media-root (width >= 28rem) {
    :where(.media-skin[data-theme="neutral"]) .media-artwork {
      inset-inline-start: calc(var(--media-spacing) * 3);
      top: calc(var(--media-spacing) * 3);
    }

    :where(.media-skin[data-theme="neutral"]) .media-title.has-artwork,
    :where(.media-skin[data-theme="neutral"]) .media-artist.has-artwork {
      padding-inline-start: calc(var(--media-spacing) * 14);
    }

    :where(.media-skin[data-theme="neutral"]) .media-title.has-artwork {
      padding-top: calc(var(--media-spacing) * 5);
    }

    :where(.media-skin[data-theme="neutral"]) .media-title.has-artwork:has(+ .media-artist) {
      padding-top: calc(var(--media-spacing) * 3.25);
    }

    :where(.media-skin[data-theme="neutral"]) .media-artist.has-artwork {
      top: calc(var(--media-spacing) * 8.25);
    }
  }

  :where(.media-skin[data-theme="neutral"])
    .media-status-indicator-captions-off-icon {
    filter: drop-shadow(0 1px 0 var(--media-shadow-current-color));
    flex-shrink: 0;
    display: none;
  }

  :where(
      :where(.media-skin[data-theme="neutral"]) .media-status-indicator
    )[data-status="captions-off"]
    .media-status-indicator-captions-off-icon {
    display: block;
  }

  :where(.media-skin[data-theme="neutral"])
    .media-status-indicator-captions-on-icon {
    filter: drop-shadow(0 1px 0 var(--media-shadow-current-color));
    flex-shrink: 0;
    display: none;
  }

  :where(
      :where(.media-skin[data-theme="neutral"]) .media-status-indicator
    )[data-status="captions-on"]
    .media-status-indicator-captions-on-icon {
    display: block;
  }

  :where(.media-skin[data-theme="neutral"])
    .media-status-indicator-fullscreen-enter-icon {
    filter: drop-shadow(0 1px 0 var(--media-shadow-current-color));
    flex-shrink: 0;
    display: none;
  }

  :where(
      :where(.media-skin[data-theme="neutral"]) .media-status-indicator
    )[data-status="fullscreen"]
    .media-status-indicator-fullscreen-enter-icon {
    display: block;
  }

  :where(.media-skin[data-theme="neutral"])
    .media-status-indicator-fullscreen-exit-icon {
    filter: drop-shadow(0 1px 0 var(--media-shadow-current-color));
    flex-shrink: 0;
    display: none;
  }

  :where(
      :where(.media-skin[data-theme="neutral"]) .media-status-indicator
    )[data-status="exit-fullscreen"]
    .media-status-indicator-fullscreen-exit-icon {
    display: block;
  }

  :where(.media-skin[data-theme="neutral"])
    .media-status-indicator-pip-enter-icon {
    filter: drop-shadow(0 1px 0 var(--media-shadow-current-color));
    flex-shrink: 0;
    display: none;
  }

  :where(
      :where(.media-skin[data-theme="neutral"]) .media-status-indicator
    )[data-status="pip"]
    .media-status-indicator-pip-enter-icon {
    display: block;
  }

  :where(.media-skin[data-theme="neutral"])
    .media-status-indicator-pip-exit-icon {
    filter: drop-shadow(0 1px 0 var(--media-shadow-current-color));
    flex-shrink: 0;
    display: none;
  }

  :where(
      :where(.media-skin[data-theme="neutral"]) .media-status-indicator
    )[data-status="exit-pip"]
    .media-status-indicator-pip-exit-icon {
    display: block;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .video-status-indicators {
    pointer-events: none;
    z-index: 2;
    color: var(--media-controls-foreground);
    grid-template-columns: repeat(3, minmax(0, 1fr));
    place-items: center;
    display: grid;
    position: absolute;
    inset: 0;
  }

  :where(.media-skin[data-theme="neutral"])
    .media-airplay-button:not([data-airplay-state="connected"]) {
    --media-icon-airplay-fill-animation: none;
    --media-icon-airplay-triangle-animation: none;
  }

  :where(.media-skin[data-theme="neutral"]) .media-airplay-button-enter-icon {
    opacity: 0;
  }

  :where(:where(.media-skin[data-theme="neutral"]) .media-airplay-button):not(
      [data-airplay-state="connected"]
    )
    .media-airplay-button-enter-icon {
    opacity: 1;
    scale: 1;
  }

  :where(.media-skin[data-theme="neutral"]) .media-airplay-button-exit-icon {
    opacity: 0;
  }

  :where(
      :where(.media-skin[data-theme="neutral"]) .media-airplay-button
    )[data-airplay-state="connected"]
    .media-airplay-button-exit-icon {
    opacity: 1;
    scale: 1;
  }

  :where(.media-skin[data-theme="neutral"]) .media-captions-button-off-icon {
    opacity: 0;
  }

  :where(:where(.media-skin[data-theme="neutral"]) .media-captions-button):not(
      [data-active]
    )
    .media-captions-button-off-icon {
    opacity: 1;
    scale: 1;
  }

  :where(.media-skin[data-theme="neutral"]) .media-captions-button-on-icon {
    opacity: 0;
  }

  :where(
      :where(.media-skin[data-theme="neutral"]) .media-captions-button
    )[data-active]
    .media-captions-button-on-icon {
    opacity: 1;
    scale: 1;
  }

  :where(.media-skin[data-theme="neutral"]) .media-cast-button-enter-icon {
    opacity: 0;
  }

  :where(:where(.media-skin[data-theme="neutral"]) .media-cast-button):not(
      [data-cast-state="connected"]
    )
    .media-cast-button-enter-icon {
    opacity: 1;
    scale: 1;
  }

  :where(.media-skin[data-theme="neutral"]) .media-cast-button-exit-icon {
    opacity: 0;
  }

  :where(
      :where(.media-skin[data-theme="neutral"]) .media-cast-button
    )[data-cast-state="connected"]
    .media-cast-button-exit-icon {
    opacity: 1;
    scale: 1;
  }

  :where(.media-skin[data-theme="neutral"])
    .media-fullscreen-button-enter-icon {
    opacity: 0;
  }

  :where(
      :where(.media-skin[data-theme="neutral"]) .media-fullscreen-button
    ):not([data-fullscreen])
    .media-fullscreen-button-enter-icon {
    opacity: 1;
    scale: 1;
  }

  :where(.media-skin[data-theme="neutral"]) .media-fullscreen-button-exit-icon {
    opacity: 0;
  }

  :where(
      :where(.media-skin[data-theme="neutral"]) .media-fullscreen-button
    )[data-fullscreen]
    .media-fullscreen-button-exit-icon {
    opacity: 1;
    scale: 1;
  }

  :where(.media-skin[data-theme="neutral"]) .media-pip-button-enter-icon {
    opacity: 0;
  }

  :where(:where(.media-skin[data-theme="neutral"]) .media-pip-button):not(
      [data-pip]
    )
    .media-pip-button-enter-icon {
    opacity: 1;
    scale: 1;
  }

  :where(.media-skin[data-theme="neutral"]) .media-pip-button-exit-icon {
    opacity: 0;
  }

  :where(:where(.media-skin[data-theme="neutral"]) .media-pip-button)[data-pip]
    .media-pip-button-exit-icon {
    opacity: 1;
    scale: 1;
  }

  :where(.media-skin[data-theme="neutral"]) .media-slider-thumbnail-image {
    transition-property: opacity;
    transition-duration: var(--media-duration);
    transition-timing-function: cubic-bezier(0, 0, 0.2, 1);
    display: block;
  }

  :where(
      :where(.media-skin[data-theme="neutral"]) .media-slider-thumbnail
    )[data-loading]
    .media-slider-thumbnail-image {
    opacity: 0;
  }

  :where(.media-skin[data-theme="neutral"])
    .media-slider-thumbnail-spinner-icon {
    z-index: 10;
    width: var(--media-icon-size, calc(var(--media-spacing) * 4.5));
    height: var(--media-icon-size, calc(var(--media-spacing) * 4.5));
    opacity: 0;
    filter: drop-shadow(0 1px 0 var(--media-shadow-current-color));
    transition-property: opacity;
    transition-duration: var(--media-duration);
    transition-timing-function: cubic-bezier(0, 0, 0.2, 1);
    position: absolute;
    top: 50%;
    left: 50%;
    translate: -50% -50%;
  }

  :where(:where(.media-skin[data-theme="neutral"]) .media-slider-thumbnail):not(
      [data-loading]
    )
    .media-slider-thumbnail-spinner-icon {
    --media-spinner-animation: none;
  }

  :where(
      :where(.media-skin[data-theme="neutral"]) .media-slider-thumbnail
    )[data-loading]
    .media-slider-thumbnail-spinner-icon {
    opacity: 1;
  }

  :where(.media-skin[data-theme="neutral"]) .media-time-slider[data-playing] {
    transition-property: --media-slider-buffer;
    transition-duration: 0.15s;
    transition-timing-function: cubic-bezier(0.4, 0, 0.2, 1);
  }

  :where(.media-skin[data-theme="neutral"]) .media-time-slider-chapter {
    --media-chapter-inset-end: 0.5;
    --media-chapter-inset-start: 0.5;
    justify-content: center;
    align-items: center;
    min-width: 0;
    min-height: 0;
    display: flex;
    position: absolute;
    inset: 0;
  }

  :where(.media-skin[data-theme="neutral"])
    .media-time-slider-chapter:first-of-type {
    --media-chapter-inset-start: 0;
  }

  :where(.media-skin[data-theme="neutral"])
    .media-time-slider-chapter:last-of-type {
    --media-chapter-inset-end: 0;
  }

  :where(.media-skin[data-theme="neutral"])
    .media-time-slider-chapter[data-orientation="horizontal"] {
    clip-path: inset(
      0 calc(100% - var(--media-slider-chapter-end)) 0
        var(--media-slider-chapter-start)
    );
  }

  :where(.media-skin[data-theme="neutral"])
    .media-time-slider-chapter[data-orientation="vertical"] {
    clip-path: inset(
      calc(100% - var(--media-slider-chapter-end)) 0
        var(--media-slider-chapter-start) 0
    );
  }

  :where(
      :where(.media-skin[data-theme="neutral"]) .media-time-slider-chapter
    )[data-highlighted]
    .media-time-slider-chapter-layer[data-orientation="horizontal"]:before {
    content: "";
    min-width: calc(var(--media-spacing) * 1.75);
  }

  :where(
      :where(.media-skin[data-theme="neutral"]) .media-time-slider-chapter
    )[data-highlighted]
    .media-time-slider-chapter-layer[data-orientation="vertical"]:before {
    content: "";
    min-height: calc(var(--media-spacing) * 1.75);
  }

  :where(.media-skin[data-theme="neutral"]) .media-time-slider-chapter-title {
    max-width: var(--media-slider-preview-max-width);
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
    overflow: hidden;
  }

  :where(.media-skin[data-theme="neutral"])
    .media-time-slider-chapter-title:empty {
    display: none;
  }

  :where(.media-skin[data-theme="neutral"]) .media-time-slider-chapter-track {
    transition-property: height, width;
    transition-duration: var(--media-duration-slow);
    transition-timing-function: cubic-bezier(0, 0, 0.2, 1);
  }

  :where(
      :where(.media-skin[data-theme="neutral"]) .media-time-slider-chapter
    )[data-highlighted]
    .media-time-slider-chapter-track[data-orientation="horizontal"] {
    height: calc(var(--media-spacing) * 1.75);
  }

  :where(.media-skin[data-theme="neutral"])
    .media-time-slider-chapter-track[data-orientation="horizontal"]:before {
    content: "";
    left: calc(
      var(--media-slider-chapter-start, 0%) +
      var(--media-spacing) *
      var(--media-chapter-inset-start, 0)
    );
    right: calc(
      100% -
      var(--media-slider-chapter-end, 100%) +
      var(--media-spacing) *
      var(--media-chapter-inset-end, 0)
    );
    clip-path: inset(-1px);
  }

  :where(
      :where(.media-skin[data-theme="neutral"]) .media-time-slider-chapter
    )[data-highlighted]
    .media-time-slider-chapter-track[data-orientation="vertical"] {
    width: calc(var(--media-spacing) * 1.75);
  }

  :where(.media-skin[data-theme="neutral"])
    .media-time-slider-chapter-track[data-orientation="vertical"]:before {
    content: "";
    top: calc(
      100% -
      var(--media-slider-chapter-end) +
      var(--media-spacing) *
      var(--media-chapter-inset-end)
    );
    bottom: calc(
      var(--media-slider-chapter-start) +
      var(--media-spacing) *
      var(--media-chapter-inset-start)
    );
    clip-path: inset(-1px);
  }

  :where(.media-skin[data-theme="neutral"]) .media-time-slider-chapters {
    border-radius: inherit;
    flex: 1;
    align-items: center;
    width: 100%;
    min-width: 0;
    height: 100%;
    min-height: 0;
    display: flex;
    position: relative;
  }

  :where(.media-skin[data-theme="neutral"]) .media-time-slider-preview-content {
    bottom: calc(100% + var(--media-slider-preview-label-offset));
    left: var(--media-preview-left, var(--media-slider-pointer));
    justify-content: center;
    gap: calc(var(--media-spacing) * 2);
    font-variant-numeric: tabular-nums;
    flex-direction: row-reverse;
    display: flex;
  }

  :where(.media-skin[data-theme="neutral"]) .media-time-slider-thumb {
    opacity: 0;
    scale: 0.7;
  }

  :where(.media-skin[data-theme="neutral"])
    .media-time-slider-thumb:focus-visible {
    opacity: 1;
  }

  :where(.media-skin[data-theme="neutral"])
    .media-time-slider-thumb[data-interactive] {
    opacity: 1;
    scale: 1;
  }

  @media (pointer: fine) {
    @media (hover: hover) {
      :where(:where(.media-skin[data-theme="neutral"]) .media-slider):hover
        .media-time-slider-thumb {
        opacity: 1;
        scale: 1;
      }
    }
  }

  :where(.media-skin[data-theme="neutral"]) .media-time-slider-value {
    font-variant-numeric: tabular-nums;
  }

  :where(.media-skin[data-theme="neutral"])
    :where(.media-slider):has(:focus-visible)
    .media-slider-preview-content,
  :where(.media-skin[data-theme="neutral"])
    :where(.media-slider-preview)[data-pointing]
    .media-slider-preview-content {
    opacity: 1;
    filter: none;
    scale: 1;
  }

  :where(.media-skin[data-theme="neutral"]) .media-slider-thumbnail {
    pointer-events: none;
    bottom: calc(100% + var(--media-slider-preview-offset));
    left: var(--media-preview-left, var(--media-slider-pointer));
    max-height: var(--media-slider-preview-max-height);
    border-radius: var(--media-popup-radius);
    background-color: var(--media-backdrop);
    overflow: hidden;
  }

  @supports (color: color-mix(in lab, red, red)) {
    :where(.media-skin[data-theme="neutral"]) .media-slider-thumbnail {
      background-color: color-mix(
        in oklab,
        var(--media-backdrop) 90%,
        transparent
      );
    }
  }

  :where(.media-skin[data-theme="neutral"])
    .media-slider-thumbnail[data-loading] {
    aspect-ratio: 16 / 9;
    width: var(--media-slider-preview-max-width);
  }

  :where(.media-skin[data-theme="neutral"])
    :where(.media-slider-thumbnail)[data-loading]
    .media-slider-thumbnail-image {
    opacity: 0;
  }

  :where(.media-skin[data-theme="neutral"])
    :where(.media-slider-thumbnail):not([data-loading])
    .media-slider-thumbnail-spinner-icon {
    --media-spinner-animation: none;
  }

  :where(.media-skin[data-theme="neutral"])
    :where(.media-slider-thumbnail)[data-loading]
    .media-slider-thumbnail-spinner-icon {
    opacity: 1;
  }

  :where(.media-skin[data-theme="neutral"]) .media-menu-badge {
    border-radius: var(--media-control-radius);
    background-color: var(--media-accent);
    padding-inline: calc(var(--media-spacing) * 1.5);
    font-size: 0.7em;
    font-weight: 600;
  }

  :where(.media-skin[data-theme="neutral"]) .media-menu-lang-badge {
    margin-inline-end: auto;
    background-color: color-mix(in oklab, currentColor 20%, transparent);
    letter-spacing: 0.04em;
  }

  :where(.media-skin[data-theme="neutral"]) .media-menu-tier {
    opacity: 0.7;
    padding-inline-start: calc(var(--media-spacing) * 0.5);
    padding-top: 1px;
    font-size: 0.7em;
    font-weight: 600;
    line-height: 1;
  }

  :where(.media-skin[data-theme="neutral"]) .media-button-icon-base {
    width: var(--media-icon-size, calc(var(--media-spacing) * 4.5));
    height: var(--media-icon-size, calc(var(--media-spacing) * 4.5));
    filter: drop-shadow(0 1px 0 var(--media-shadow-current-color));
    text-shadow: inherit;
    grid-row-start: 1;
    grid-column-start: 1;
  }

  @container media-root (width < 20rem) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-airplay-button {
      display: none;
    }
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .video-controls-backdrop {
    pointer-events: none;
    z-index: 1;
    border-radius: inherit;
    background-image: var(--media-controls-gradient);
    background-size: 100% var(--media-controls-bottom-gradient-height);
    transition-property: opacity;
    transition-duration: var(--media-duration-controls);
    background-position: bottom;
    background-repeat: no-repeat;
    transition-timing-function: cubic-bezier(0, 0, 0.2, 1);
    position: absolute;
    inset: 0;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .video-controls-backdrop:not([data-started]) {
    visibility: var(--media-controls-before-start, hidden);
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .video-controls-backdrop:not([data-visible]) {
    opacity: 0;
  }

  @container not style(--media-controls-before-start: visible) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-backdrop:not([data-started]) {
      opacity: 0;
    }
  }

  @container media-root (width < 22.5rem) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-captions-button {
      display: none;
    }
  }

  @container media-root (width < 17.5rem) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-cast-button {
      display: none;
    }
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .video-controls-center {
    pointer-events: none;
    z-index: 2;
    align-items: center;
    gap: calc(var(--media-spacing) * 6);
    transition-property: filter, opacity, scale;
    transition-duration: calc(var(--media-duration-controls) / 2);
    transition-timing-function: cubic-bezier(0, 0, 0.2, 1);
    display: flex;
    position: absolute;
    top: 50%;
    left: 50%;
    translate: -50% -50%;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .video-controls-center:where(:dir(rtl), [dir="rtl"], [dir="rtl"] *) {
    flex-direction: row-reverse;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .video-controls-center:not([data-visible]) {
    scale: var(--media-hidden-scale) var(--media-hidden-scale);
    opacity: 0;
    transition-duration: var(--media-duration-controls);
  }

  :where(
      :where(.media-skin[data-theme="neutral"][data-preset="video"])
        .video-controls-center-buffering
    )[data-visible]
    .video-controls-center {
    display: none;
  }

  @media (pointer: fine) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-center:not([data-visible]) {
      filter: blur(var(--media-hidden-blur));
    }
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .video-controls-center-buffering {
    display: contents;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .video-controls-center-button {
    pointer-events: auto;
    color: var(--media-controls-foreground) !important;
  }

  :where(
      :where(.media-skin[data-theme="neutral"][data-preset="video"])
        .video-controls-center
    ):not([data-visible])
    .video-controls-center-button {
    pointer-events: none;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .video-controls-center-play {
    --media-backdrop: var(--primaryColor);
    width: calc(var(--media-spacing) * 14.5) !important;
    height: calc(var(--media-spacing) * 14.5) !important;
    background-color: var(--media-backdrop) !important;
    corner-shape: round !important;
    border-radius: 50% !important;
  }

  @supports (color: color-mix(in lab, red, red)) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-center-play {
      background-color: color-mix(
        in oklab,
        var(--media-backdrop) 40%,
        transparent
      ) !important;
    }
  }

  @media (hover: hover) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-center-play:hover {
      background-color: var(--media-backdrop) !important;
    }

    @supports (color: color-mix(in lab, red, red)) {
      :where(.media-skin[data-theme="neutral"][data-preset="video"])
        .video-controls-center-play:hover {
        background-color: color-mix(
          in oklab,
          var(--media-backdrop) 60%,
          transparent
        ) !important;
      }
    }
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .video-controls-center-play:focus-visible {
    background-color: var(--media-backdrop) !important;
  }

  @supports (color: color-mix(in lab, red, red)) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-center-play:focus-visible {
      background-color: color-mix(
        in oklab,
        var(--media-backdrop) 60%,
        transparent
      ) !important;
    }
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .video-controls-center-play[data-started]:not(:focus-visible) {
    pointer-events: var(
      --media-center-play-started-pointer-events,
      none
    ) !important;
    opacity: var(--media-center-play-started-opacity, 0) !important;
  }

  @media (prefers-reduced-transparency: reduce), (prefers-contrast: more) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-center-play {
      background-color: var(--media-background) !important;
    }
  }

  @container media-root (width < 22.5rem) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-center-play {
      width: calc(var(--media-spacing) * 10) !important;
      height: calc(var(--media-spacing) * 10) !important;
    }
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .video-controls-center-play-icon {
    width: calc(var(--media-spacing) * 7) !important;
    height: calc(var(--media-spacing) * 7) !important;
  }

  @container media-root (width < 22.5rem) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-center-play-icon {
      width: calc(var(--media-spacing) * 5) !important;
      height: calc(var(--media-spacing) * 5) !important;
    }
  }

  @container media-root (width < 10rem) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-compact-backdrop {
      display: none !important;
    }

    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-compact-center {
      --media-center-play-started-opacity: 1;
      --media-center-play-started-pointer-events: auto;
    }
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .video-controls-content {
    inset-inline: calc(var(--media-spacing) * 0.5);
    bottom: calc(var(--media-spacing) * 0.5);
    z-index: 2;
    align-items: center;
    column-gap: calc(var(--media-spacing) * 2);
    border-radius: var(--media-controls-radius);
    padding: var(--media-spacing);
    color: var(--media-controls-foreground);
    transition-property: filter, opacity, translate;
    transition-duration: calc(var(--media-duration-controls) / 2);
    text-shadow: 0 1px 0 var(--media-shadow-current-color);
    background-color: #0000;
    transition-timing-function: cubic-bezier(0, 0, 0.2, 1);
    display: flex;
    position: absolute;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .video-controls-content:where(:dir(rtl), [dir="rtl"], [dir="rtl"] *) {
    flex-direction: row-reverse;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .video-controls-content:not([data-started]) {
    visibility: var(--media-controls-before-start, hidden);
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .video-controls-content:not([data-visible]) {
    pointer-events: none;
    translate: 0 var(--media-hidden-offset);
    opacity: 0;
    transition-duration: var(--media-duration-controls);
  }

  @media (pointer: fine) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-content:not([data-visible]) {
      filter: blur(var(--media-hidden-blur));
    }
  }

  @media (prefers-reduced-transparency: reduce), (prefers-contrast: more) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-content {
      background-color: var(--media-background);
    }
  }

  @container media-root (width >= 42rem) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-content {
      inset-inline: calc(var(--media-spacing) * 2);
      bottom: calc(var(--media-spacing) * 2);
      --media-popover-side-offset: calc(var(--media-spacing) * 3);
      --media-tooltip-side-offset: var(--media-popover-side-offset);
    }
  }

  @container not style(--media-controls-before-start: visible) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-content:not([data-started]) {
      opacity: 0;
    }
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .video-controls-end {
    flex: 1;
    justify-content: flex-end;
    align-items: center;
    gap: 1px;
    display: flex;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .video-controls-end:where(:dir(rtl), [dir="rtl"], [dir="rtl"] *) {
    flex-direction: row-reverse;
  }

  @container media-root (width >= 42rem) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-end {
      flex: none;
    }
  }

  @container media-root (width < 42rem) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-end {
      transition: mask-position var(--media-duration-instant) ease-out;
      -webkit-mask-position: 100% 0;
      mask-position: 100% 0;
      -webkit-mask-size: 400% 100%;
      mask-size: 400% 100%;
      -webkit-mask-repeat: no-repeat;
      mask-repeat: no-repeat;
    }

    :where(
        :where(.media-skin[data-theme="neutral"][data-preset="video"])
          .video-controls-content
      ):has([data-volume-level][aria-expanded="true"])
      .video-controls-end {
      -webkit-mask-image: linear-gradient(to right, #0000 10%, #000 25% 100%);
      mask-image: linear-gradient(to right, #0000 10%, #000 25% 100%);
      -webkit-mask-position: 0 0;
      mask-position: 0 0;
    }
  }

  @container media-root (width < 12.5rem) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-fullscreen-button {
      display: none;
    }
  }

  @container media-root (width < 17.5rem) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-pip-button {
      display: none;
    }
  }

  @container media-root (width < 10rem) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-play-button {
      display: none !important;
    }
  }

  @container media-root (width < 15rem) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-settings-button {
      display: none;
    }
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .video-controls-start {
    flex: 1;
    align-items: center;
    gap: 1px;
    display: flex;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .video-controls-start:where(:dir(rtl), [dir="rtl"], [dir="rtl"] *) {
    flex-direction: row-reverse;
  }

  @container media-root (width >= 42rem) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-start {
      flex: none;
    }
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .video-controls-time {
    margin-left: calc(var(--media-spacing) * 3);
    transition-property: opacity;
    transition-duration: var(--media-duration-instant);
    transition-timing-function: cubic-bezier(0, 0, 0.2, 1);
  }

  :where(
      :where(.media-skin[data-theme="neutral"][data-preset="video"])
        .video-controls-content
    ):has([data-volume-level][aria-expanded="true"])
    .video-controls-time {
    opacity: 0;
  }

  @container media-root (width < 10rem) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-time {
      display: none !important;
    }
  }

  @container media-root (width < 17.5rem) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-time {
      margin-left: calc(var(--media-spacing) * 1.5);
    }
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .video-controls-trailing {
    align-items: center;
    gap: 1px;
    display: flex;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .video-controls-trailing:where(:dir(rtl), [dir="rtl"], [dir="rtl"] *) {
    flex-direction: row-reverse;
  }

  @container media-root (width < 10rem) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-volume-button {
      display: none;
    }
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .video-controls-wrap {
    flex-wrap: wrap;
  }

  @container media-root (width < 17.5rem) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-wrap {
      column-gap: var(--media-spacing);
    }
  }

  @container media-root (width >= 42rem) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-wrap {
      flex-wrap: nowrap;
    }
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .video-controls-queue {
    z-index: 3;
    display: flex;
    flex-direction: row;
    gap: var(--media-spacing);
    inset-block-start: calc(var(--media-spacing) * 2);
    inset-inline-end: calc(var(--media-spacing) * 2);
    transition-property: filter, opacity, translate;
    transition-duration: calc(var(--media-duration-controls) / 2);
    transition-timing-function: cubic-bezier(0, 0, 0.2, 1);
    position: absolute;
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .video-controls-queue:not([data-visible]) {
    pointer-events: none;
    translate: 0
      calc(min(var(--media-hidden-offset), var(--media-control-size)) * -1);
    opacity: 0;
    transition-duration: var(--media-duration-controls);
  }

  @media (pointer: fine) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-queue:not([data-visible]) {
      filter: blur(var(--media-hidden-blur));
    }
  }

  @container media-root (width >= 28rem) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-queue {
      inset-block-start: calc(var(--media-spacing) * 3);
      inset-inline-end: calc(var(--media-spacing) * 3);
    }
  }

  @container media-root (width < 15rem) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-controls-queue {
      display: none;
    }
  }

  .media-skin[data-preset="video"]:has(.video-controls-queue .media-button) .media-title,
  .media-skin[data-preset="video"]:has(.video-controls-queue .media-button) .media-artist {
    padding-inline-end: calc(var(--media-spacing) * 25);
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .video-time-slider-group {
    padding-inline: calc(var(--media-spacing) * 1.5);
    --media-slider-height: calc(var(--media-spacing) * 5);
    flex: 0 0 100%;
    order: -1;
    align-items: center;
    display: flex;
    container: video-time-controls / inline-size;
  }

  @container media-root (width < 10rem) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-time-slider-group {
      display: none;
    }
  }

  @container media-root (width >= 42rem) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-time-slider-group {
      min-width: 0;
      transition: mask-position var(--media-duration-instant) ease-out;
      --media-slider-height: calc(var(--media-spacing) * 8);
      flex: 1;
      order: 0;
      -webkit-mask-position: 100% 0;
      mask-position: 100% 0;
      -webkit-mask-size: 200% 100%;
      mask-size: 200% 100%;
      -webkit-mask-repeat: no-repeat;
      mask-repeat: no-repeat;
    }

    :where(
        :where(.media-skin[data-theme="neutral"][data-preset="video"])
          .video-controls-content
      ):has([data-volume-level][aria-expanded="true"])
      .video-time-slider-group {
      -webkit-mask-image: linear-gradient(to right, #0000 10%, #000 25% 100%);
      mask-image: linear-gradient(to right, #0000 10%, #000 25% 100%);
      -webkit-mask-position: 0 0;
      mask-position: 0 0;
    }
  }

  :where(.media-skin[data-theme="neutral"][data-preset="video"])
    .media-time-group {
    align-items: center;
    gap: var(--media-spacing);
    display: flex;
  }

  .media-skin[data-preset="video"] :is(.media-time-duration-value, .media-time-separator) {
    display: inline;
    color: var(--media-controls-foreground);
  }

  @supports (color: color-mix(in lab, red, red)) {
    .media-skin[data-preset="video"] :is(.media-time-duration-value, .media-time-separator) {
      color: color-mix(in oklab, var(--media-controls-foreground) 60%, transparent);
    }
  }

  @media (pointer: fine) {
    :where(.media-skin[data-theme="neutral"][data-preset="video"])
      .video-skin:not([data-controls-visible]),
    :where(
      .media-skin[data-theme="neutral"][data-preset="video"]
    ).video-skin:not([data-controls-visible]) {
      cursor: none;
    }
  }

  .video-skin > [data-cross-origin-frame],
  :scope.video-skin > [data-cross-origin-frame] {
    border-radius: inherit;
    width: 100%;
    min-width: 0;
    max-width: 100%;
    min-height: 0;
    margin: 0;
    display: block;
    height: 100% !important;
  }

  /* Cues are drawn by CaptionsOverlay.vue */
  .video-skin video::cue {
    visibility: hidden;
    color: transparent;
    background: transparent;
    text-shadow: none;
    opacity: 0;
  }
}

@layer utilities;
</style>
