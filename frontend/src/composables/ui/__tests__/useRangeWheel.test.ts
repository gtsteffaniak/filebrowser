// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { effectScope } from "vue";
import { useRangeWheel } from "@/composables/ui/useRangeWheel.ts";

function setup(value: string) {
  const input = document.createElement("input");
  input.type = "range";
  input.min = "0";
  input.max = "2";
  input.step = "0.05";
  input.value = value;
  const onInput = vi.fn();
  const onChange = vi.fn();
  input.addEventListener("input", onInput);
  input.addEventListener("change", onChange);
  const scope = effectScope();
  const api = scope.run(() => useRangeWheel());
  if (!api) throw new Error("scope did not run");
  input.addEventListener("wheel", api.onRangeWheel);
  const wheel = (deltaY: number) => {
    const event = new WheelEvent("wheel", { deltaY, cancelable: true });
    input.dispatchEvent(event);
    return event;
  };
  return { input, onInput, onChange, scope, wheel };
}

describe("useRangeWheel", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("steps on each tick and commits once", () => {
    const { input, onInput, onChange, wheel } = setup("1");
    wheel(-100);
    wheel(-100);
    expect(input.value).toBe("1.1");
    expect(onInput).toHaveBeenCalledTimes(2);
    expect(onChange).not.toHaveBeenCalled();
    vi.runAllTimers();
    expect(onChange).toHaveBeenCalledTimes(1);
  });

  it("commits when the pointer leaves or the scope is disposed", () => {
    const { input, onChange, scope, wheel } = setup("1");
    wheel(100);
    input.dispatchEvent(new Event("pointerleave"));
    expect(onChange).toHaveBeenCalledTimes(1);
    wheel(100);
    scope.stop();
    expect(onChange).toHaveBeenCalledTimes(2);
    vi.runAllTimers();
    expect(onChange).toHaveBeenCalledTimes(2);
  });

  it("emits nothing at a limit and ignores disabled or horizontal scrolling", () => {
    const { input, onInput, wheel } = setup("2");
    expect(wheel(-100).defaultPrevented).toBe(true);
    expect(wheel(0).defaultPrevented).toBe(false);
    input.disabled = true;
    expect(wheel(100).defaultPrevented).toBe(false);
    expect(onInput).not.toHaveBeenCalled();
  });
});
