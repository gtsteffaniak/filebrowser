import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/store/index.ts", () => ({ state: { prompts: [] }, getters: {}, mutations: {} }));
import NextPrevious from "../nextPrevious.vue";

const context = {
  enabled: true,
  currentView: "mdzipViewer",
  isMediaFile: false,
  hasNext: true,
  hasPrevious: true,
  next: vi.fn(),
  prev: vi.fn(),
};
let target: HTMLElement;
const handler = (event: KeyboardEvent) => NextPrevious.methods?.keyEvent.call(context, event);
beforeEach(() => {
  vi.clearAllMocks();
  context.currentView = "mdzipViewer";
  context.isMediaFile = false;
  target = document.createElement("div");
  document.body.appendChild(target);
  window.addEventListener("keydown", handler);
});
afterEach(() => { window.removeEventListener("keydown", handler); target.remove(); });

function press(key: string, element = target, options: KeyboardEventInit = {}) {
  const event = new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true, ...options });
  element.dispatchEvent(event);
  return event;
}

describe("preview arrow-key navigation", () => {
  it.each(["input", "textarea", "select"])("keeps arrow keys inside %s", (tag) => {
    const field = document.createElement(tag);
    target.appendChild(field);
    expect(press("ArrowRight", field).defaultPrevented).toBe(false);
    expect(press("ArrowLeft", field).defaultPrevented).toBe(false);
    expect(context.next).not.toHaveBeenCalled();
    expect(context.prev).not.toHaveBeenCalled();
  });

  it("keeps arrow keys in nested editable content", () => {
    target.setAttribute("contenteditable", "true");
    const child = document.createElement("span");
    target.appendChild(child);
    expect(press("ArrowRight", child).defaultPrevented).toBe(false);
    expect(context.next).not.toHaveBeenCalled();
  });

  it("respects a key handled by the viewer", () => {
    target.addEventListener("keydown", (event) => event.preventDefault());
    press("ArrowRight");
    expect(context.next).not.toHaveBeenCalled();
  });

  it("still navigates outside editable controls", () => {
    expect(press("ArrowRight").defaultPrevented).toBe(true);
    expect(press("ArrowLeft").defaultPrevented).toBe(true);
    expect(context.next).toHaveBeenCalledTimes(1);
    expect(context.prev).toHaveBeenCalledTimes(1);
  });

  it("retains editor and media-seeking exclusions", () => {
    context.currentView = "editor";
    press("ArrowRight");
    context.currentView = "mediaPlayer";
    context.isMediaFile = true;
    press("ArrowRight");
    expect(context.next).not.toHaveBeenCalled();
    press("ArrowRight", target, { ctrlKey: true });
    expect(context.next).toHaveBeenCalledTimes(1);
  });
});
