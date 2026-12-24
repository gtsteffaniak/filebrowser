import { expect, it, vi } from "vitest";

const { notify } = vi.hoisted(() => ({ notify: { showError: vi.fn(), showSuccess: vi.fn() } }));
vi.mock("@/notify", () => ({ notify }));
vi.mock("@/store", () => ({ state: {} }));

import { notifyMoveCopyResult } from "./appNotifications.js";

it("claims success only when a move left nothing behind, and gives each reason once", () => {
  notifyMoveCopyResult({ succeeded: [{}], failed: [{ message: "name taken" }, { message: "name taken" }] }, "Moved!");
  expect(notify.showSuccess).not.toHaveBeenCalled();
  expect(notify.showError).toHaveBeenCalledExactlyOnceWith("Some operations failed: 1 succeeded, 2 failed (name taken)");
  notifyMoveCopyResult({ succeeded: [{}], failed: [] }, "Moved!");
  expect(notify.showSuccess).toHaveBeenCalledOnce();
});
