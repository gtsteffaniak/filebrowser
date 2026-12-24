import { expect, it, vi } from "vitest";
import { router } from "../index.ts";

vi.unmock("@/router/index.ts");
vi.mock("@/utils/config/constants.ts", () => ({ globalVars: { baseURL: "/" } }));
vi.mock("@/utils/users/auth.js", () => ({}));
vi.mock("@/utils/transfer/uploadNavigationGuard.ts", () => ({}));
vi.mock("@/i18n/index.ts", () => ({ default: { global: { t: vi.fn() } } }));
vi.mock("@/views/Errors.vue", () => ({ default: {} }));
vi.mock("@/views/Files.vue", () => ({ default: {} }));
vi.mock("@/views/Layout.vue", () => ({ default: {} }));
vi.mock("@/views/Login.vue", () => ({ default: {} }));
vi.mock("@/views/Settings.vue", () => ({ default: {} }));
vi.mock("@/views/Tools.vue", () => ({ default: {} }));

it.each(["/files", "/files/"])("resolves %s to the source folders", (path) => {
  expect(router.resolve(path).name).toBe("SourceFolders");
});

it.each(["/files/Movies", "/files/TV%20Shows/Season/"])("opens %s in Files", (path) => {
  expect(router.resolve(path).name).toBe("Files");
});
