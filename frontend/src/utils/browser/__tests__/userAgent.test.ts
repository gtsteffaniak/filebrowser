import { afterEach, describe, expect, it } from "vitest";
import { isChromiumBasedBrowser } from "../userAgent.ts";

function setUserAgent(ua: string) {
  Object.defineProperty(navigator, "userAgent", {
    value: ua,
    configurable: true,
  });
}

describe("isChromiumBasedBrowser", () => {
  afterEach(() => {
    setUserAgent("");
  });

  it("detects Edge on Android", () => {
    setUserAgent(
      "Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 Chrome/120.0.0.0 Mobile Safari/537.36 EdgA/120.0.0.0",
    );
    expect(isChromiumBasedBrowser()).toBe(true);
  });

  it("excludes Firefox on Android", () => {
    setUserAgent(
      "Mozilla/5.0 (Android 14; Mobile; rv:128.0) Gecko/128.0 Firefox/128.0",
    );
    expect(isChromiumBasedBrowser()).toBe(false);
  });

  it("excludes iOS Safari", () => {
    setUserAgent(
      "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Version/17.0 Mobile/15E148 Safari/604.1",
    );
    expect(isChromiumBasedBrowser()).toBe(false);
  });
});
