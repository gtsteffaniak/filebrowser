import { describe, expect, it } from "vitest";
import { wopiEditorUrl } from "./wopiEditorUrl.ts";

const actionUrl =
  "https://office.example.com/browser/abc/cool.html?WOPISrc=https%3A%2F%2Ffiles.example.com%2Fwopi%2Ffiles%2F123&lang=en&closebutton=1";

describe("wopiEditorUrl", () => {
  it("asks Collabora for its dark theme in dark mode", () => {
    const url = new URL(wopiEditorUrl(actionUrl, "collabora", true));
    expect(url.searchParams.get("ui_defaults")).toBe("UITheme=dark");
  });

  it("asks Collabora for its light theme in light mode", () => {
    const url = new URL(wopiEditorUrl(actionUrl, "collabora", false));
    expect(url.searchParams.get("ui_defaults")).toBe("UITheme=light");
  });

  it("does not use Collabora's darkTheme parameter", () => {
    // It would override ui_defaults with a value Collabora ignores
    const url = new URL(wopiEditorUrl(actionUrl, "collabora", true));
    expect(url.searchParams.has("darkTheme")).toBe(false);
  });

  it("keeps the backend's parameters", () => {
    const url = new URL(wopiEditorUrl(actionUrl, "collabora", true));
    expect(url.origin + url.pathname).toBe("https://office.example.com/browser/abc/cool.html");
    expect(url.searchParams.get("WOPISrc")).toBe("https://files.example.com/wopi/files/123");
    expect(url.searchParams.get("lang")).toBe("en");
    expect(url.searchParams.get("closebutton")).toBe("1");
  });

  it("leaves other editors' URLs unchanged", () => {
    expect(wopiEditorUrl(actionUrl, "onlyoffice", true)).toBe(actionUrl);
  });
});
