import { type App, type ComponentPublicInstance, createApp, nextTick } from "vue";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { fetchJSON as fetchApiJSON, fetchURL as fetchApiURL } from "@/api/utils.ts";
import type { UserDefaultsEnforcement } from "@/types/settings.ts";
import type { UserObject } from "@/types/users.ts";
import { createUserEditSession, destroyUserEditSession, getUserEditSession } from "@/utils/users/userEditSession.ts";
import { applySectionsToFlatUser, sectionsFromFlatUser } from "@/utils/users/userProfileSections.ts";

const { fetchURL, fetchJSON, state, mutations } = vi.hoisted(() => ({
  fetchURL: vi.fn<typeof fetchApiURL>(),
  fetchJSON: vi.fn<typeof fetchApiJSON>(),
  state: { user: { username: "admin" }, enforcedUserDefaults: {} as Partial<UserDefaultsEnforcement> },
  mutations: { closeTopPrompt: vi.fn() },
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
vi.mock("@/notify", () => ({ notify: { showSuccessToast: vi.fn(), showError: vi.fn() } }));
vi.mock("@/i18n/index.ts", () => ({ default: { global: { t: (key: string) => key } } }));
vi.mock("@/utils/users/auth.ts", () => ({ validateLogin: vi.fn() }));
vi.mock("@/components/settings/UserProfilePreferences.vue", () => ({
  default: {
    props: ["modelValue"],
    emits: ["update:modelValue"],
    template: `
      <select aria-label="test-locale" :value="modelValue.ui.locale"
        @change="$emit('update:modelValue', {
          ...modelValue, ui: { ...modelValue.ui, locale: $event.target.value }
        })">
        <option value="eu">Euskara</option>
        <option value="es">Español</option>
        <option value="en">English</option>
      </select>
    `,
  },
}));

import { getUser } from "@/api/users.ts";
import UserEdit from "../UserEdit.vue";
import UserEditPreferences from "../UserEditPreferences.vue";

interface PreferencesVm extends ComponentPublicInstance {
  profileSections: { ui: { locale: string } };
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

let app: App | undefined;
let root: HTMLElement;
let preferences: PreferencesVm;
function openPreferences(user: Partial<UserObject>): void {
  createUserEditSession({ user, profileUser: { ...user } });
  root = document.createElement("div");
  document.body.append(root);
  app = createApp(UserEditPreferences);
  app.config.globalProperties.$t = (key: string) => key;
  preferences = app.mount(root) as PreferencesVm;
}

function passwordChangeToggle() {
  return root.querySelector<HTMLInputElement>('input[aria-label="settings.requirePasswordChange"]');
}

afterEach(() => {
  app?.unmount();
  app = undefined;
  root.remove();
  destroyUserEditSession();
  state.enforcedUserDefaults = {};
  fetchURL.mockReset();
  fetchJSON.mockReset();
});

describe("locale changes in user edit preferences", () => {
  it("refreshes the selected language after each draft update", async () => {
    openPreferences({ username: "user", loginMethod: "password", locale: "eu" });
    await nextTick();
    const select = root.querySelector<HTMLSelectElement>('[aria-label="test-locale"]');
    if (!select) throw new Error("Missing locale select");
    expect(select.value).toBe("eu");

    for (const locale of ["es", "en", "eu"]) {
      select.value = locale;
      select.dispatchEvent(new Event("change", { bubbles: true }));
      await nextTick();
      expect(getUserEditSession()?.profileUser?.locale).toBe(locale);
      expect(preferences.profileSections.ui.locale).toBe(locale);
      expect(select.value).toBe(locale);
    }
  });
});

describe("password changes in user edit preferences", () => {
  it.each([false, true])("passes the changed requirement to the parent save (initially %s)", async (initial) => {
    const user: Partial<UserObject> = { username: "user", loginMethod: "password", requirePasswordChange: initial };
    applySectionsToFlatUser(user, sectionsFromFlatUser(user));
    const draft = {
      ...data(),
      user: { ...user },
      profileUser: { ...user },
      loaded: true,
      groupsReady: true,
      isNew: false,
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

    openPreferences(user);
    await nextTick();
    const toggle = passwordChangeToggle();
    expect(toggle?.checked).toBe(initial);
    toggle?.click();
    await nextTick();
    expect(getUserEditSession()?.user?.requirePasswordChange).toBe(!initial);
    expect(getUserEditSession()?.profileUser?.requirePasswordChange).toBe(!initial);

    await editor.save({ preventDefault: vi.fn() });
    expect(fetchURL).toHaveBeenCalledTimes(1);
    const [url, request] = fetchURL.mock.calls[0] ?? [];
    expect(url).toMatch(/\/api\/users\?username=user$/);
    expect(request?.method).toBe("PATCH");
    const body = JSON.parse(String(request?.body)) as { which: string[]; data: Partial<UserObject> };
    expect(body).toEqual({
      which: ["requirePasswordChange"],
      data: { requirePasswordChange: !initial },
    });

    app?.unmount();
    root.remove();
    fetchJSON.mockResolvedValue({ ...user, ...body.data });
    openPreferences(await getUser("user"));
    await nextTick();
    expect(passwordChangeToggle()?.checked).toBe(!initial);
  });

  it("hides the toggle for externally authenticated users", async () => {
    openPreferences({ username: "user", loginMethod: "oidc" });
    await nextTick();
    expect(passwordChangeToggle()).toBeNull();
  });

  it("disables an enforced requirement", async () => {
    state.enforcedUserDefaults = { account: { requirePasswordChange: true } };
    openPreferences({ username: "user", loginMethod: "password", requirePasswordChange: true });
    await nextTick();
    expect(passwordChangeToggle()?.disabled).toBe(true);
  });
});
