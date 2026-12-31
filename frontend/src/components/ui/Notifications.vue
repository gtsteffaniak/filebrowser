<template>
  <div id="notifications-container">
    <transition-group name="notification" tag="div" class="notifications-list">
      <div
        v-for="notification in notifications"
        :key="notification.id"
        :data-notification-id="notification.id"
        :class="['notification-item', 'border-radius', notification.type, { swiping: isSwiping(notification.id) }]"
        :style="swipeStyle(notification.id)"
        @mouseenter="pauseTimer(notification.id, 'hover')"
        @mouseleave="resumeTimer(notification.id, 'hover')"
        @pointerdown="onPointerDown($event, notification.id)"
        @pointermove="onPointerMove($event, notification.id)"
        @pointerup="onPointerUp(notification.id)"
        @pointercancel="onPointerUp(notification.id)"
      >
        <i class="material-symbols" @click="notify.closeNotification(notification.id)">close</i>
        <div class="notification-content-wrapper">
          <div class="notification-header">
            <i v-if="notification.icon" class="material-symbols notification-icon">
              {{ notification.icon }}
            </i>
            <div class="notification-message">{{ notification.message }}</div>
          </div>
          <div v-if="notification.buttons && notification.buttons.length > 0" class="notification-buttons">
            <button
              type="button"
              v-for="(button, btnIndex) in notification.buttons"
              :key="btnIndex"
              :class="['button', button.className]"
              @click="handleButtonClick(button)"
              :aria-label="button.label"
              :title="button.label"
            >
              {{ button.label }}
            </button>
          </div>
        </div>
        <div
          v-if="notification.hasCountdown"
          class="notification-progress-bar"
        >
          <div
            class="notification-progress-fill"
            :style="{
              width: `${notification.progress}%`
            }"
          ></div>
        </div>
      </div>
    </transition-group>
  </div>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, reactive, shallowRef } from "vue";
import { notify } from "@/notify/index.ts";
import type { ActiveNotification, NotificationButton } from "@/notify/message.ts";

type PauseReason = "hover" | "selection" | "swipe";

interface SwipeState {
  element: HTMLElement;
  startX: number;
  startY: number;
  deltaX: number;
  dragging: boolean;
  rejected: boolean;
  closing?: boolean;
  width: number;
  pointerId: number;
}

const swipeDistance = 180; // in px
const swipeCommitDistance = swipeDistance / 15;

const notifications = shallowRef<ActiveNotification[]>([]);
const swipe = reactive(new Map<string, SwipeState>());
const pause = new Map<string, Set<PauseReason>>();
let selectionId: string | null = null;

function handleButtonClick(button: NotificationButton): void {
  button.action?.();
}

/** Notifications timer can be paused by hover, text selection and in-progress swipe */
function pauseTimer(notificationId: string, reason: PauseReason): void {
  const reasons = pause.get(notificationId) ?? new Set<PauseReason>();
  pause.set(notificationId, reasons.add(reason));
  notify.pauseAutoClose(notificationId);
}

function resumeTimer(notificationId: string, reason: PauseReason): void {
  const reasons = pause.get(notificationId);
  if (!reasons) return;
  reasons.delete(reason);
  if (reasons.size === 0) {
    pause.delete(notificationId);
    notify.resumeAutoClose(notificationId);
  }
}

function handleSelectionChange(): void {
  const selection = window.getSelection();
  let activeId: string | null = null;

  if (selection?.anchorNode && selection.toString()) {
    const node = selection.anchorNode;
    const anchorEl = node instanceof Element ? node : node.parentElement;
    activeId = anchorEl?.closest<HTMLElement>(".notification-item")?.dataset.notificationId ?? null;
  }
  if (activeId === selectionId) return;
  if (selectionId) resumeTimer(selectionId, "selection");
  if (activeId) pauseTimer(activeId, "selection");
  selectionId = activeId;
}

function isSwiping(notificationId: string): boolean {
  return !!swipe.get(notificationId)?.dragging;
}

function swipeStyle(notificationId: string) {
  const swipeState = swipe.get(notificationId);
  if (!swipeState || (!swipeState.dragging && !swipeState.deltaX)) return {};
  const distance = Math.abs(swipeState.deltaX);
  return {
    transform: `translateX(${swipeState.deltaX}px)`,
    opacity: Math.max(0, 1 - distance / swipeState.width),
  };
}

function onPointerDown(event: PointerEvent, notificationId: string): void {
  if (event.button !== 0) return;
  const element = event.currentTarget as HTMLElement;
  swipe.set(notificationId, {
    element,
    startX: event.clientX,
    startY: event.clientY,
    deltaX: 0,
    dragging: false,
    rejected: false,
    width: element.offsetWidth || 240,
    pointerId: event.pointerId,
  });
}

function onPointerMove(event: PointerEvent, notificationId: string): void {
  const swipeState = swipe.get(notificationId);
  if (!swipeState || swipeState.rejected) return;

  const deltaX = event.clientX - swipeState.startX;
  const deltaY = event.clientY - swipeState.startY;

  if (!swipeState.dragging) {
    // If the browser has already started highlighting text let it continue
    if (window.getSelection()?.toString()) {
      swipeState.rejected = true;
      return;
    }
    const isHorizontal = Math.abs(deltaX) > Math.abs(deltaY) * 1.2;
    if (isHorizontal && Math.abs(deltaX) > swipeCommitDistance) {
      swipeState.element.setPointerCapture?.(swipeState.pointerId);
      pauseTimer(notificationId, "swipe");
      swipeState.dragging = true;
    } else if (!isHorizontal && Math.abs(deltaY) > swipeCommitDistance) {
      swipeState.rejected = true;
      return;
    }
  }
  if (swipeState.dragging) {
    event.preventDefault();
    swipeState.deltaX = deltaX;
  }
}

function onPointerUp(notificationId: string): void {
  const swipeState = swipe.get(notificationId);
  if (!swipeState || swipeState.closing) return;
  if (!swipeState.dragging) {
    swipe.delete(notificationId);
    return;
  }
  swipeState.element.releasePointerCapture?.(swipeState.pointerId);
  swipeState.dragging = false;
  const threshold = Math.max(swipeDistance, swipeState.width * 0.55);
  if (Math.abs(swipeState.deltaX) > threshold) {
    swipeState.closing = true;
    swipeState.deltaX = Math.sign(swipeState.deltaX) * swipeState.width * 1.2;
    pause.delete(notificationId);
    notify.closeNotification(notificationId);
    setTimeout(() => swipe.delete(notificationId), 250);
  } else {
    swipeState.deltaX = 0;
    resumeTimer(notificationId, "swipe");
  }
}

function handleWindowPointerEnd(event: PointerEvent): void {
  for (const [notificationId, swipeState] of swipe) {
    if (swipeState.pointerId === event.pointerId) {
      onPointerUp(notificationId);
    }
  }
}

/** Takes the new list and drops the state of closed notifications */
function updateNotifications(list: ActiveNotification[]): void {
  notifications.value = list;
  const activeIds = new Set(list.map((n) => n.id));
  for (const id of pause.keys()) {
    if (!activeIds.has(id)) pause.delete(id);
  }
  for (const id of swipe.keys()) {
    if (!activeIds.has(id)) swipe.delete(id);
  }
  if (selectionId && !activeIds.has(selectionId)) {
    selectionId = null;
  }
}

onMounted(() => {
  notifications.value = notify.getNotifications();
  notify.setUpdateCallback(updateNotifications);
  window.addEventListener("pointerup", handleWindowPointerEnd, true);
  window.addEventListener("pointercancel", handleWindowPointerEnd, true);
  document.addEventListener("selectionchange", handleSelectionChange);
});

onBeforeUnmount(() => {
  window.removeEventListener("pointerup", handleWindowPointerEnd, true);
  window.removeEventListener("pointercancel", handleWindowPointerEnd, true);
  document.removeEventListener("selectionchange", handleSelectionChange);
});
</script>

<style>
#notifications-container {
  position: fixed;
  bottom: 0;
  right: 0;
  z-index: 20;
  pointer-events: none;
  margin: 1em;
}

.notifications-list {
  display: flex;
  flex-direction: column-reverse;
  align-items: flex-end;
  gap: 0.5em;
}

.notification-item {
  color: #fff;
  position: relative;
  max-width: 90vw;
  height: auto;
  bottom: 0;
  right: 0;
  display: flex;
  padding: 0.5em;
  align-items: center;
  transition: right 1s ease, transform 0.35s cubic-bezier(0.22, 1, 0.36, 1), opacity 0.35s ease;
  z-index: 21;
  pointer-events: all;
  user-select: text;
  overflow: hidden;
  touch-action: pan-y;
}

.notification-item.swiping {
  transition: none;
  cursor: grabbing;
}

/* selection color for better visibility (since the selection color is the same as --primaryColor) */
.notification-item ::selection {
  background: rgb(255 255 255 / 80%);
  color: #000;
}

.notification-content-wrapper {
  flex: 1;
  display: flex;
  flex-direction: column;
  min-width: 0;
}

.notification-header {
  display: flex;
  align-items: center;
  gap: 0.5em;
}

.notification-message {
  color: white;
  padding: 1em;
  flex: 1;
  overflow-wrap: break-word;
}

.notification-icon {
  font-size: 1.5em;
  opacity: 0.9;
  flex-shrink: 0;
}

.notification-buttons {
  display: flex;
  gap: 0.5em;
  flex-wrap: wrap;
  margin-top: 0.25em;
}

/* Override button colors for notifications - buttons should be white on colored backgrounds */
.notification-buttons .button {
  color: white !important;
  border-color: rgb(255 255 255 / 30%);
}

.notification-buttons .button:hover {
  background: rgb(255 255 255 / 10%);
  border-color: rgb(255 255 255 / 50%);
}

.notification-item > .material-symbols:first-child {
  cursor: pointer;
  font-size: 1.75em;
  opacity: 0.8;
}

.notification-item > .material-symbols:first-child:hover {
  opacity: 1;
}

.notification-item.success {
  background: var(--primaryColor);
}

.notification-item.error {
  background: var(--red);
}

.notification-item.action {
  background: var(--primaryColor);
}

/* Slide-in animation */
.notification-enter-active {
  transition: right 1s ease;
}

.notification-leave-active {
  transition: right 0.3s ease, max-height 0.2s ease, padding 0.2s ease, margin 0.2s ease, opacity 0.2s ease;
  overflow: hidden;
}

.notification-enter-from {
  right: -50em;
}

.notification-enter-to {
  right: 0;
}

.notification-leave-from {
  right: 0;
  max-height: 500px;
  opacity: 1;
}

.notification-leave-to {
  right: -50em;
  max-height: 0;
  padding-top: 0;
  padding-bottom: 0;
  margin: 0;
  opacity: 0;
}

.notification-move {
  transition: transform 0.3s ease;
}

/* Progress bar for the remaining timeout */
.notification-progress-bar {
  position: absolute;
  bottom: 0;
  left: 0;
  right: 0;
  height: 3px;
  background: rgb(255 255 255 / 25%);
  overflow: hidden;
}

.notification-progress-fill {
  height: 100%;
  background: rgb(255 255 255 / 70%);
  transition: width 0.1s linear;
}
</style>
