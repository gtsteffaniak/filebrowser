// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { type App, createApp, nextTick } from "vue";

const store = vi.hoisted(() => {
  const confirm = vi.fn();
  const prompt = { props: {} as { allowSkip?: boolean; operation?: "copy"; destSource?: string } };
  const permissions: Record<string, { modify: boolean }> = { data: { modify: false }, inbox: { modify: true } };
  return {
    confirm,
    prompt,
    getters: {
      currentPrompt: () => ({ confirm, props: prompt.props }),
      sourcePermissions: (source?: string) => permissions[source ?? "data"],
      isShare: () => false,
    },
    state: { shareInfo: {} },
  };
});
vi.mock("@/store/index.ts", () => store);

import ReplaceRename from "../ReplaceRename.vue";

let app: App | undefined;
afterEach(() => {
  app?.unmount();
  document.body.replaceChildren();
  store.confirm.mockReset();
});

it("submits only one conflict action while confirmation is pending", async () => {
  const { promise, resolve } = Promise.withResolvers<void>();
  store.confirm.mockReturnValue(promise);
  store.prompt.props = { allowSkip: true, destSource: "inbox" };

  const root = document.createElement("div");
  document.body.append(root);
  app = createApp(ReplaceRename, { promptId: 1 });
  app.config.globalProperties.$t = (key: string) => key;
  app.mount(root);
  const overwrite = root.querySelector<HTMLButtonElement>(".button--red");
  const rename = root.querySelector<HTMLButtonElement>(".button--blue");
  if (!overwrite || !rename) throw new Error("Missing conflict actions");

  overwrite.click();
  overwrite.click();
  rename.click();
  await nextTick();

  expect(store.confirm).toHaveBeenCalledTimes(1);
  expect(store.confirm).toHaveBeenCalledWith(expect.any(MouseEvent), "overwrite");
  expect([...root.querySelectorAll("button")].every((button) => button.disabled)).toBe(true);

  resolve();
  await promise;
  await nextTick();
  expect(overwrite.disabled).toBe(false);
});


describe("ReplaceRename replace permission", () => {
  function mount(props: typeof store.prompt.props): HTMLButtonElement | null {
    store.prompt.props = props;
    const root = document.createElement("div");
    document.body.append(root);
    app = createApp(ReplaceRename);
    app.config.globalProperties.$t = (key: string) => key;
    app.mount(root);
    return root.querySelector<HTMLButtonElement>('button[aria-label="general.replace"]');
  }

  it("offers Replace when the destination allows modify, even if the browsed source does not", () => {
    expect(mount({ operation: "copy", destSource: "inbox" })).not.toBeNull();
  });

  it("checks the browsed source when no destination is given", () => {
    expect(mount({ operation: "copy" })).toBeNull();
  });
});
