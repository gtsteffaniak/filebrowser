import { describe, expect, it, vi } from "vitest";

vi.mock("@/api", () => ({ usersApi: {}, settingsApi: {}, authApi: {}, accessApi: {} }));
vi.mock("@/api/utils.ts", () => ({}));
vi.mock("@/router/index.ts", () => ({ router: {} }));
vi.mock("@/store", () => ({ state: {}, mutations: {} }));
vi.mock("@/store/state.ts", () => ({ state: {} }));
vi.mock("@/store/mutations.ts", () => ({ mutations: {} }));
vi.mock("@/store/eventBus", () => ({ eventBus: { emit: vi.fn() } }));
vi.mock("@/notify", () => ({ notify: {} }));
vi.mock("@/i18n/index.ts", () => ({ default: { global: { t: (key) => key } } }));
vi.mock("@/utils/auth", () => ({ validateLogin: vi.fn() }));

import UserEdit from "./UserEdit.vue";

describe("passkey section in the user editor", () => {
  it.each([
    ["the signed-in user", { username: "admin" }, true],
    ["another user", { username: "user" }, false],
    ["a new user", { username: "", isNew: true }, false],
    ["the signed-in user with passkeys disabled", { username: "admin", passkeyAvailable: false }, false],
  ])("%s", (_name, { username, isNew = false, passkeyAvailable = true }, expected) => {
    const shown = UserEdit.computed.showPasskeySection.call({
      globalVars: { passkeyAvailable },
      isNew,
      stateUser: { username: "admin" },
      user: { username },
    });
    expect(shown).toBe(expected);
  });
});
