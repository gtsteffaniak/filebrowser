import { onScopeDispose } from "vue";

const COMMIT_DELAY_MS = 300;

/**
 * Lets the mouse wheel change a hovered <input type="range">: `@wheel="onRangeWheel"`
 * In simpler words: change the values by hovering the mouse on slider and using the wheel.
 */
export function useRangeWheel(): { onRangeWheel: (event: WheelEvent) => void; cancelWheelCommit: () => void } {
  let pending: HTMLInputElement | null = null;
  let timer: ReturnType<typeof setTimeout> | undefined;

  function cancelWheelCommit(): void {
    clearTimeout(timer);
    pending?.removeEventListener("pointerleave", commit);
    pending = null;
  }

  function commit(): void {
    const input = pending;
    if (!input) return;
    cancelWheelCommit();
    input.dispatchEvent(new Event("change", { bubbles: true }));
  }

  function onRangeWheel(event: WheelEvent): void {
    const input = event.currentTarget;
    if (!(input instanceof HTMLInputElement) || input.disabled || event.deltaY === 0) return;
    event.preventDefault();

    const previous = input.value;
    if (event.deltaY < 0) input.stepUp();
    else input.stepDown();
    if (input.value === previous) return;

    if (pending !== input) commit();
    pending = input;
    clearTimeout(timer);
    timer = setTimeout(commit, COMMIT_DELAY_MS);
    input.addEventListener("pointerleave", commit);
    input.dispatchEvent(new Event("input", { bubbles: true }));
  }

  onScopeDispose(commit);

  return { onRangeWheel, cancelWheelCommit };
}
