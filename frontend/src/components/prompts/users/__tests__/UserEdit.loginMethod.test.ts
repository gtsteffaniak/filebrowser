import { afterEach, describe, expect, it, vi } from "vitest";
import type { fetchJSON as fetchApiJSON, fetchURL as fetchApiURL } from "@/api/utils.ts";
import type { UserObject } from "@/types/users.ts";
import { createUserEditSession, destroyUserEditSession } from "@/utils/users/userEditSession.ts";
import { applySectionsToFlatUser, sectionsFromFlatUser } from "@/utils/users/userProfileSections.ts";

const { fetchURL, fetchJSON, state, mutations, notify } = vi.hoisted(() => ({
  fetchURL: vi.fn<typeof fetchApiURL>(),
  fetchJSON: vi.fn<typeof fetchApiJSON>(),
  state: { user: { username: "admin", permissions: { admin: true } }, enforcedUserDefaults: {} },
  mutations: { closeTopPrompt: vi.fn() },
  notify: { showSuccessToast: vi.fn(), showError: vi.fn() },
}));
vi.mock("@/api/settings.ts", () => ({}));
vi.mock("@/api/auth.ts", () => ({}));
vi.mock("@/api/access.ts", () => ({}));
vi.mock("@/api/utils.ts", () => ({ fetchURL, fetchJSON }));
vi.mock("@/router/index.ts", () => ({ router: {} }));
vi.mock("@/store", () => ({ state, mutations }));
vi.mock("@/store/state.ts", () => ({ state }));
vi.mock("@/store/mutations.ts", () => ({ mutations }));
vi.mock("@/store/eventBus", () => ({ eventBus: { emit: vi.fn() } }));
vi.mock("@/notify", () => ({ notify }));
vi.mock("@/i18n/index.ts", () => ({ default: { global: { t: (key: string) => key } } }));
vi.mock("@/utils/users/auth.ts", () => ({ validateLogin: vi.fn() }));

import UserEdit from "../UserEdit.vue";

interface NewUserExtras {
  isNew: boolean;
  globalVars: { passwordAvailable: boolean };
  passwordPolicy: { valid: boolean; minLength: number };
  canUpdatePassword: boolean;
}

interface EditorContext {
  user: Partial<UserObject>;
  profileUser: Partial<UserObject>;
  originalSnapshot?: object;
  syncEditAccountForm(): void;
  buildEditableSnapshot(): object;
  onLoginMethodChange(method: string): void;
  save(event: Pick<Event, "preventDefault">): Promise<void>;
  saveGroups(): void;
}

type EditorMethod = (this: EditorContext, ...args: never[]) => void;

interface UserEditOptions {
  data(...args: never[]): object;
  methods: Record<string, EditorMethod>;
}

const { data, methods } = UserEdit as UserEditOptions;

function openEditor(user: Partial<UserObject>, extra: Partial<NewUserExtras> = {}): EditorContext {
  applySectionsToFlatUser(user, sectionsFromFlatUser(user));
  const draft = {
    ...data(),
    user: { ...user },
    profileUser: { ...user },
    stateUser: state.user,
    loaded: true,
    groupsReady: true,
    isNew: false,
    ...extra,
    enforcedAccount: {},
    enforcedAccountPermissions: {},
    enforcedPreferences: {},
    $t: (key: string) => key,
  };
  const editor = draft as typeof draft & EditorContext;
  for (const [name, method] of Object.entries(methods)) {
    Object.assign(editor, { [name]: method.bind(editor) });
  }
  editor.saveGroups = vi.fn();
  editor.syncEditAccountForm();
  editor.originalSnapshot = editor.buildEditableSnapshot();
  return editor;
}

afterEach(() => {
  destroyUserEditSession();
  fetchURL.mockReset();
  fetchJSON.mockReset();
  notify.showError.mockReset();
});

describe("login method changes in the user editor", () => {
  it.each([false, true])("sends the new login method on save (session holds a profile copy: %s)", async (sessionCopy) => {
    const editor = openEditor({ username: "user", loginMethod: "password" });
    if (sessionCopy) {
      createUserEditSession({ user: editor.user, profileUser: { ...editor.profileUser } });
    }
    editor.onLoginMethodChange("oidc");
    await editor.save({ preventDefault: vi.fn() });

    expect(fetchURL).toHaveBeenCalledTimes(1);
    const [url, request] = fetchURL.mock.calls[0] ?? [];
    expect(url).toMatch(/\/api\/users\?username=user$/);
    expect(request?.method).toBe("PATCH");
    expect(JSON.parse(String(request?.body))).toEqual({
      which: ["loginMethod"],
      data: { loginMethod: "oidc" },
    });
  });

  it("creates a new user with the chosen login method and no password", async () => {
    const editor = openEditor({ username: "user", loginMethod: "password" }, {
      isNew: true,
      globalVars: { passwordAvailable: true },
      passwordPolicy: { valid: false, minLength: 8 },
      canUpdatePassword: false,
    });
    fetchURL.mockResolvedValue(new Response(null, { status: 201, headers: { Location: "/api/users?username=user" } }));
    editor.onLoginMethodChange("oidc");
    await editor.save({ preventDefault: vi.fn() });

    expect(notify.showError).not.toHaveBeenCalled();
    expect(fetchURL).toHaveBeenCalledTimes(1);
    const [url, request] = fetchURL.mock.calls[0] ?? [];
    expect(url).toMatch(/\/api\/users$/);
    expect(request?.method).toBe("POST");
    expect(JSON.parse(String(request?.body))).toEqual(expect.objectContaining({
      data: expect.objectContaining({ loginMethod: "oidc" }),
    }));
  });

  it("sends nothing after switching away and back", async () => {
    const editor = openEditor({ username: "user", loginMethod: "password" });
    editor.onLoginMethodChange("oidc");
    editor.onLoginMethodChange("password");
    await editor.save({ preventDefault: vi.fn() });
    expect(fetchURL).not.toHaveBeenCalled();
  });
});
