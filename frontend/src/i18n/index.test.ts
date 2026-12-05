import { afterEach, describe, expect, it, vi } from "vitest";
import { detectLocale } from "./index.ts";

function setBrowserLocales(language: string, languages: string[]) {
  vi.stubGlobal("navigator", { language, languages });
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("detectLocale", () => {
  it("maps Hong Kong Chinese to Traditional Chinese", () => {
    setBrowserLocales("zh-HK", ["zh-HK", "zh-TW", "en-US"]);

    expect(detectLocale()).toBe("zhTW");
  });

  it("checks the next preferred language when an earlier one is unsupported", () => {
    setBrowserLocales("xx-XX", ["xx-XX", "zh-TW", "en-US"]);

    expect(detectLocale()).toBe("zhTW");
  });

  it("falls back to navigator.language when navigator.languages is empty", () => {
    setBrowserLocales("zh-HK", []);

    expect(detectLocale()).toBe("zhTW");
  });

  it("keeps the existing Simplified Chinese fallback for generic zh", () => {
    setBrowserLocales("zh", ["zh"]);

    expect(detectLocale()).toBe("zhCN");
  });

  it("keeps the existing regional fallback for other languages", () => {
    setBrowserLocales("sv", ["sv"]);

    expect(detectLocale()).toBe("svSE");
  });
});
