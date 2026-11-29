import type { Component } from "vue";
import { getters, mutations, state } from "@/store/index.ts";

export interface TooltipPoint {
  x: number;
  y: number;
}

interface TooltipTouchPoint {
  clientX: number;
  clientY: number;
}

/** Anything a tooltip position can be read from: a mouse or touch event, or a bare coordinate pair. */
export interface TooltipEventSource {
  clientX?: number;
  clientY?: number;
  changedTouches?: ArrayLike<TooltipTouchPoint>;
  touches?: ArrayLike<TooltipTouchPoint>;
  currentTarget?: EventTarget | null;
}

/** An event the tooltip handlers may need to cancel (tap and click handling). */
export type TooltipInteractionEvent = TooltipEventSource &
  Pick<Event, "preventDefault" | "stopPropagation">;

export interface ComponentTooltipOptions {
  component: Component;
  componentProps?: Record<string, unknown>;
  event: TooltipEventSource;
  /** Any CSS width, e.g. "22rem". */
  width?: string | null;
}

export interface ComponentTooltipInteractionOptions
  extends Omit<ComponentTooltipOptions, "event"> {
  event: TooltipInteractionEvent;
}

let dismissHandler: ((event: MouseEvent) => void) | null = null;
let dismissTimer: ReturnType<typeof setTimeout> | null = null;
let tapCooldown = false;
let tapCooldownTimer: ReturnType<typeof setTimeout> | null = null;
let globalDismissListenersRegistered = false;

function onGlobalDismiss(): void {
  if (state.tooltip.show) {
    hideInteractiveTooltip(true);
  }
}

function ensureGlobalDismissListeners(): void {
  if (globalDismissListenersRegistered || typeof document === "undefined") {
    return;
  }
  globalDismissListenersRegistered = true;
  document.addEventListener("scroll", onGlobalDismiss, {
    capture: true,
    passive: true,
  });
  window.addEventListener("popstate", onGlobalDismiss);
  window.addEventListener("hashchange", onGlobalDismiss);
}

ensureGlobalDismissListeners();

export function useTapForTooltip(): boolean {
  if (getters.isMobile()) {
    return true;
  }
  if (typeof window !== "undefined" && typeof window.matchMedia === "function") {
    return window.matchMedia("(hover: none)").matches;
  }
  return false;
}

export function tooltipEventCoords(event: TooltipEventSource): TooltipPoint {
  const touch = event.changedTouches?.[0] ?? event.touches?.[0];
  if (touch) {
    return { x: touch.clientX, y: touch.clientY };
  }
  if (typeof event.clientX === "number" && typeof event.clientY === "number") {
    return { x: event.clientX, y: event.clientY };
  }
  if (event.currentTarget instanceof Element) {
    const rect = event.currentTarget.getBoundingClientRect();
    return {
      x: rect.left + rect.width / 2,
      y: rect.top + rect.height / 2,
    };
  }
  return { x: 0, y: 0 };
}

function isTooltipTrigger(target: EventTarget | null): boolean {
  return (
    target instanceof Element &&
    target.closest(".tooltip-info-icon, .floating-tooltip") !== null
  );
}

function isTapOpenedTooltip(): boolean {
  return state.tooltip.show && state.tooltip.pointerEvents;
}

function startTapCooldown(): void {
  tapCooldown = true;
  if (tapCooldownTimer) {
    clearTimeout(tapCooldownTimer);
  }
  tapCooldownTimer = setTimeout(() => {
    tapCooldown = false;
    tapCooldownTimer = null;
  }, 300);
}

export function shouldIgnoreOutsideTap(): boolean {
  return tapCooldown;
}

function unregisterTooltipDismiss(): void {
  if (dismissTimer) {
    clearTimeout(dismissTimer);
    dismissTimer = null;
  }
  if (!dismissHandler) {
    return;
  }
  document.removeEventListener("click", dismissHandler);
  dismissHandler = null;
}

function registerTooltipDismiss(): void {
  unregisterTooltipDismiss();
  dismissHandler = (event: MouseEvent): void => {
    if (tapCooldown || isTooltipTrigger(event.target)) {
      return;
    }
    hideInteractiveTooltip(true);
  };
  dismissTimer = setTimeout(() => {
    dismissTimer = null;
    if (dismissHandler) {
      document.addEventListener("click", dismissHandler);
    }
  }, 0);
}

export function hideInteractiveTooltip(force = false): void {
  if (!force && useTapForTooltip() && isTapOpenedTooltip()) {
    return;
  }
  unregisterTooltipDismiss();
  mutations.hideTooltip();
}

export function showHoverTooltip(content: string, event: TooltipEventSource): void {
  const { x, y } = tooltipEventCoords(event);
  mutations.showTooltip({
    content,
    x,
    y,
    pointerEvents: false,
  });
}

function showTapTooltip(content: string, event: TooltipEventSource): void {
  const { x, y } = tooltipEventCoords(event);
  mutations.showTooltip({
    content,
    x,
    y,
    pointerEvents: true,
  });
  registerTooltipDismiss();
}

export function isTooltipContentVisible(content: string): boolean {
  return (
    state.tooltip.show &&
    !state.tooltip.component &&
    state.tooltip.content === content
  );
}

export function onTooltipHelpMouseEnter(event: TooltipEventSource, content: string): void {
  if (tapCooldown || isTapOpenedTooltip()) {
    return;
  }
  showHoverTooltip(content, event);
}

export function onTooltipHelpMouseLeave(): void {
  if (isTapOpenedTooltip()) {
    return;
  }
  hideInteractiveTooltip(true);
}

export function onTooltipHelpTouchEnd(event: TooltipInteractionEvent, content: string): void {
  if (!useTapForTooltip()) {
    return;
  }
  event.preventDefault();
  event.stopPropagation();
  startTapCooldown();
  unregisterTooltipDismiss();
  showTapTooltip(content, event);
}

export function onTooltipHelpClick(event: TooltipInteractionEvent, content: string): void {
  event.preventDefault();
  event.stopPropagation();
  if (useTapForTooltip()) {
    return;
  }
  showHoverTooltip(content, event);
}

export function showHoverComponentTooltip({
  component,
  componentProps,
  event,
  width,
}: ComponentTooltipOptions): void {
  const { x, y } = tooltipEventCoords(event);
  mutations.showTooltip({
    component,
    componentProps,
    x,
    y,
    width: width ?? null,
    pointerEvents: false,
  });
}

function showTapComponentTooltip({
  component,
  componentProps,
  event,
  width,
}: ComponentTooltipOptions): void {
  const { x, y } = tooltipEventCoords(event);
  mutations.showTooltip({
    component,
    componentProps,
    x,
    y,
    width: width ?? null,
    pointerEvents: true,
  });
  registerTooltipDismiss();
}

export function onComponentTooltipTouchEnd(options: ComponentTooltipInteractionOptions): void {
  if (!useTapForTooltip()) {
    return;
  }
  const { event } = options;
  event.preventDefault();
  event.stopPropagation();
  startTapCooldown();
  unregisterTooltipDismiss();
  showTapComponentTooltip(options);
}

export function onComponentTooltipClick(options: ComponentTooltipInteractionOptions): void {
  const { event } = options;
  event.preventDefault();
  event.stopPropagation();
  if (useTapForTooltip()) {
    return;
  }
  showHoverComponentTooltip(options);
}
