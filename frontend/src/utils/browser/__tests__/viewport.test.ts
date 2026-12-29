import { afterEach, describe, expect, it, vi } from "vitest";

import {
  initViewportLayoutListener,
  isMobileLayout,
  isMobileLayoutWidth,
  resetViewportLayoutForTests,
} from "@/utils/browser/viewport.ts";

describe(isMobileLayoutWidth, () => {
  it("is true at the breakpoint", () => {
    expect(isMobileLayoutWidth(768)).toBe(true);
  });

  it("is false above the breakpoint", () => {
    expect(isMobileLayoutWidth(769)).toBe(false);
  });
});

describe("isMobileLayout ref", () => {
  afterEach(() => {
    resetViewportLayoutForTests();
    isMobileLayout.value = false;
    vi.unstubAllGlobals();
  });

  it("initializes from matchMedia.matches", () => {
    const matchMedia = vi.fn(() => ({
      matches: true,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }));
    vi.stubGlobal("matchMedia", matchMedia);

    initViewportLayoutListener();
    expect(isMobileLayout.value).toBe(true);
    expect(matchMedia).toHaveBeenCalledWith("(max-width: 768px)");
  });

  it("updates only on matchMedia change (not window resize)", () => {
    type Listener = (event: Pick<MediaQueryListEvent, "matches">) => void;
    const listeners = new Map<string, Listener>();
    vi.stubGlobal("matchMedia", () => ({
      matches: false,
      addEventListener: (type: string, fn: Listener) => listeners.set(type, fn),
      removeEventListener: (type: string, fn: Listener) => {
        if (listeners.get(type) === fn) {
          listeners.delete(type);
        }
      },
    }));

    initViewportLayoutListener();
    expect(isMobileLayout.value).toBe(false);

    window.dispatchEvent(new Event("resize"));
    expect(isMobileLayout.value).toBe(false);

    listeners.get("change")?.({ matches: true });
    expect(isMobileLayout.value).toBe(true);
  });
});
