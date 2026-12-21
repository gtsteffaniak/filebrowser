import { describe, expect, it } from "vitest";
import { zoneFromClientX } from "@/player/playback/gestureZones.ts";

describe("gesture zone helpers", () => {
  const rect = { left: 0, width: 300, top: 0, height: 200 };

  it("classifies left, center, and right zones", () => {
    expect(zoneFromClientX(50, rect)).toBe("left");
    expect(zoneFromClientX(150, rect)).toBe("center");
    expect(zoneFromClientX(250, rect)).toBe("right");
  });
});
