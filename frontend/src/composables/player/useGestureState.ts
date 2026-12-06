import { ref } from "vue";

/** Long-press state of the swipe/long-press gestures */
export function useGestureState() {
  // Long-press for 2x speed (touch only)
  const longPressTimer = ref<number | null>(null);
  const longPressPending = ref(false);
  const longPressTriggered = ref(false);
  const longPressPreviousSpeed = ref(1);

  function clearLongPressTimer(): void {
    if (longPressTimer.value) {
      clearTimeout(longPressTimer.value);
      longPressTimer.value = null;
    }
  }

  return {
    longPressTimer,
    longPressPending,
    longPressTriggered,
    longPressPreviousSpeed,
    clearLongPressTimer,
  };
}

export type GestureState = ReturnType<typeof useGestureState>;
