import { describe, expect, it } from "vitest";

import type { ActivityDetails, ActivityEntry, ActivityEventType } from "@/types/activity.ts";

import { buildActivityDetailBadges, buildActivityDetailRows, activityEventTypeBadgeClass } from "../activityDetails.ts";

function makeEntry(eventType: ActivityEventType, details: ActivityDetails): ActivityEntry {
  return { id: 1, createdAt: 0, username: "admin", eventType, details };
}

describe("access activity detail formatting", () => {
  const createRow = makeEntry("accessCreate", {
    changes: [
      { field: "ruleType", to: "deny" },
      { field: "ruleCategory", to: "user" },
      { field: "value", to: "admin" },
    ],
  });

  const deleteRow = makeEntry("accessDelete", {
    changes: [
      { field: "ruleType", to: "deny" },
      { field: "ruleCategory", to: "user" },
      { field: "value", to: "admin" },
    ],
  });

  const updateRow = makeEntry("accessUpdate", {
    changes: [{ field: "oldPath", from: "/a", to: "/b" }],
  });

  it("shows create properties without from/to arrows", () => {
    const rows = buildActivityDetailRows(createRow);
    expect(rows.find((row) => row.id === "change-ruleType")?.value).toBe("deny");
    expect(rows.find((row) => row.id === "change-value")?.value).toBe("admin");
  });

  it("shows delete properties without from/to arrows", () => {
    const badges = buildActivityDetailBadges(deleteRow);
    expect(badges.find((badge) => badge.id === "change-ruleType")?.text).toBe(
      "ruleType: deny",
    );
  });

  it("shows update changes with from/to arrows", () => {
    const rows = buildActivityDetailRows(updateRow);
    expect(rows.find((row) => row.id === "change-oldPath")?.value).toBe("/a → /b");
  });
});

describe(activityEventTypeBadgeClass, () => {
  it("maps event categories to badge modifiers", () => {
    expect(activityEventTypeBadgeClass("accessDelete")).toBe("event-type-badge--delete");
    expect(activityEventTypeBadgeClass("accessCreate")).toBe("event-type-badge--create");
    expect(activityEventTypeBadgeClass("accessUpdate")).toBe("event-type-badge--change");
    expect(activityEventTypeBadgeClass("login")).toBe("event-type-badge--auth");
    expect(activityEventTypeBadgeClass("download")).toBe("event-type-badge--default");
  });
});
