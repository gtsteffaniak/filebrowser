import { afterEach, describe, expect, it, vi } from "vitest";
import { notify } from "@/notify/index.ts";
import { copyToClipboard } from "./clipboard.js";

vi.mock("@/i18n/index.ts", () => ({ default: { global: { t: (key: string) => key } } }));
vi.mock("@/notify/index.ts", () => ({ notify: { showSuccessToast: vi.fn(), showErrorToast: vi.fn() } }));

describe("clipboard fallback on HTTP", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.clearAllMocks();
    Reflect.deleteProperty(document, "execCommand");
  });

  it.each(["success", "denied", "exception"])("reports %s and removes the temporary field", async (result) => {
    vi.stubGlobal("navigator", {});
    const command = vi.fn(() => {
      if (result === "exception") throw new Error("Unavailable");
      return result === "success";
    });
    Object.defineProperty(document, "execCommand", { configurable: true, value: command });
    const success = result === "success";
    expect(await copyToClipboard("private text")).toBe(success);
    expect(command).toHaveBeenCalledWith("copy");
    expect(document.querySelector("textarea")).toBeNull();
    if (success) {
      expect(notify.showSuccessToast).toHaveBeenCalledWith("buttons.copySuccess");
      expect(notify.showErrorToast).not.toHaveBeenCalled();
    } else {
      expect(notify.showErrorToast).toHaveBeenCalledWith("buttons.copyFailed");
      expect(notify.showSuccessToast).not.toHaveBeenCalled();
    }
  });
});
