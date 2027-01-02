import i18n from "@/i18n/index.ts";
import { notify } from "@/notify/index.ts";
import { mutations } from "@/store/mutations.ts";
import { state } from "@/store/state.ts";
import type { UserObject, UserPinnedItemPatch } from "@/types/users.ts";
import { getObjectProperty, setObjectProperty } from "@/utils/browser/object.ts";
import { getApiPath } from "@/utils/files/url.ts";
import { fetchJSON, fetchURL, HttpError } from "./utils.ts";

type PasswordHeaders = Record<string, string>;

const excludedUpdateKeys = ["name", "all"];

// Password logins: send without X-Password first; if the server asks for it, prompt and retry once.
async function withActorPassword<T>(send: (headers: PasswordHeaders) => Promise<T>): Promise<T> {
  try {
    return await send({});
  } catch (err) {
    const needsPassword =
      state.user?.loginMethod === "password" &&
      err instanceof HttpError &&
      err.status === 401 &&
      err.message.includes("X-Password");
    if (!needsPassword) {
      throw err;
    }
    return new Promise<T>((resolve, reject) => {
      mutations.showPrompt({
        name: "password",
        props: {
          infoText: i18n.global.t("prompts.confirmPasswordToSaveUser"),
          submitLabel: i18n.global.t("general.confirm"),
          submitCallback: async (actorPassword: string) => {
            try {
              resolve(await send({ "X-Password": encodeURIComponent(actorPassword) }));
            } catch (retryErr) {
              reject(retryErr);
            }
          },
        },
      });
    });
  }
}

export async function getAllUsers(): Promise<UserObject[]> {
  try {
    return await fetchJSON<UserObject[]>(getApiPath("users"));
  } catch (err) {
    notify.showError((err instanceof Error && err.message) || "Failed to fetch users");
    throw err;
  }
}

export async function getUser(username: string): Promise<UserObject> {
  try {
    return await fetchJSON<UserObject>(getApiPath("users", { username }));
  } catch (err) {
    notify.showError((err instanceof Error && err.message) || `Failed to fetch user: ${username}`);
    throw err;
  }
}

/** Resolves to the new user's Location header */
export function createUser(user: Partial<UserObject>): Promise<string | null> {
  const body = JSON.stringify({ which: [], data: user });
  return withActorPassword(async (headers) => {
    const res = await fetchURL(getApiPath("users"), { method: "POST", body, headers });
    if (res.status !== 201) {
      throw new Error("Failed to create user");
    }
    return res.headers.get("Location");
  });
}

export async function updateUser(user: Partial<UserObject>, which: string[]): Promise<void> {
  if (!Array.isArray(which) || which.length === 0) {
    throw new Error("users.update requires a non-empty which array of field names");
  }
  const fields = which.filter((item) => !excludedUpdateKeys.includes(item.toLowerCase()));
  if (fields.length === 0) {
    throw new Error("users.update requires at least one field name in which");
  }
  if (user.username === "anonymous") {
    return;
  }

  let data = {};
  for (const key of fields) {
    const value = getObjectProperty(user, key);
    if (value !== undefined) {
      data = setObjectProperty(data, key, value);
    }
  }

  const apiPath = getApiPath("users", { username: user.username });
  const body = JSON.stringify({ which: fields, data });
  await withActorPassword(async (headers) => {
    await fetchURL(apiPath, { method: "PATCH", body, headers });
  });
}

export async function patchUserPinnedItem({ source, path, name, action = "add" }: UserPinnedItemPatch): Promise<void> {
  await fetchURL(getApiPath("users/pinned-items", { action }), {
    method: "PATCH",
    body: JSON.stringify({ source, path, name }),
  });
}

export async function deleteUser(username: string): Promise<void> {
  await withActorPassword(async (headers) => {
    await fetchURL(getApiPath("users", { username }), { method: "DELETE", headers });
  });
}
