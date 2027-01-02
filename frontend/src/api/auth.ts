import i18n from "@/i18n/index.ts";
import { notify } from "@/notify/index.ts";
import { mutations } from "@/store/mutations.ts";
import { state } from "@/store/state.ts";
import type {
  ApiToken,
  AuthErrorBody,
  CreateApiTokenParams,
  DeleteApiTokenParams,
  GenerateOtpResponse,
  PasskeyActorOptions,
  PasskeyBeginResponse,
  PasskeyCreationOptionsJSON,
  PasskeyDescriptorJSON,
  PasskeyRequestOptionsJSON,
} from "@/types/auth.ts";
import { getApiPath } from "@/utils/files/url.ts";
import { fetchJSON, fetchURL, HttpError } from "./utils.ts";

const passkeyCancelledName = "PasskeyActorPasswordCancelled";

async function readTextError(res: Response, fallback: string): Promise<string> {
  const text = await res.text();
  try {
    return (JSON.parse(text) as AuthErrorBody).message || fallback;
  } catch {
    return text || fallback;
  }
}

async function readJsonError(res: Response, fallback: string): Promise<string> {
  try {
    return ((await res.json()) as AuthErrorBody).message || fallback;
  } catch {
    return fallback;
  }
}

// POST /api/auth/password/change-required
export async function changeRequiredPassword(
  username: string,
  currentPassword: string,
  newPassword: string,
  otp = "",
): Promise<void> {
  const res = await fetch(getApiPath("auth/password/change-required", { username }), {
    method: "POST",
    credentials: "same-origin",
    headers: {
      "Content-Type": "application/json",
      "X-Password": encodeURIComponent(currentPassword),
      "X-Secret": otp,
    },
    body: JSON.stringify({
      password: newPassword,
      passwordConfirm: newPassword,
    }),
  });
  if (res.status !== 200) {
    throw new Error(await readTextError(res, "Forbidden"));
  }
}

// POST /api/auth/login
export async function login(
  username: string,
  password = "",
  recaptcha = "",
  otp = "",
): Promise<void> {
  const res = await fetch(getApiPath("auth/login", { username, recaptcha }), {
    method: "POST",
    credentials: "same-origin",
    headers: {
      "X-Password": encodeURIComponent(password),
      "X-Secret": otp,
    },
  });
  if (res.status !== 200) {
    throw new Error(await readTextError(res, "Forbidden"));
  }
}

// POST /api/auth/logout
export async function logout(): Promise<void> {
  try {
    await fetchURL(getApiPath("auth/logout"), { method: "POST" });
  } catch (err) {
    notify.showError((err instanceof Error && err.message) || "Failed to logout");
    throw err;
  }
}

// POST /api/auth/signup
export async function signup(username: string, password: string, otp?: string): Promise<void> {
  const res = await fetch(getApiPath("auth/signup"), {
    method: "POST",
    credentials: "same-origin",
    headers: {
      "Content-Type": "application/json",
    },
    body: JSON.stringify({
      username,
      password,
      ...(otp ? { otp } : {}),
    }),
  });
  if (res.status !== 201) {
    throw new Error(await readJsonError(res, String(res.status)));
  }
}

// POST /api/auth/otp/generate
export async function generateOTP(username: string, password: string): Promise<GenerateOtpResponse> {
  try {
    const res = await fetch(getApiPath("auth/otp/generate", { username }), {
      method: "POST",
      credentials: "same-origin",
      headers: {
        "X-Password": encodeURIComponent(password),
      },
    });
    if (!res.ok) {
      throw new Error(await readJsonError(res, "Failed to generate OTP"));
    }
    return (await res.json()) as GenerateOtpResponse;
  } catch (err) {
    notify.showError((err instanceof Error && err.message) || "Failed to generate OTP");
    throw err;
  }
}

// POST /api/auth/otp/verify
export async function verifyOTP(username: string, password: string, otp: string): Promise<void> {
  try {
    const res = await fetch(getApiPath("auth/otp/verify", { username }), {
      method: "POST",
      credentials: "same-origin",
      headers: {
        "X-Password": encodeURIComponent(password),
        "X-Secret": otp,
      },
    });
    if (res.status !== 200) {
      throw new Error(await readJsonError(res, "Failed to verify OTP"));
    }
  } catch (err) {
    notify.showError((err instanceof Error && err.message) || "Failed to verify OTP");
    throw err;
  }
}

// POST /api/auth/renew
export async function renew(): Promise<void> {
  try {
    await fetchURL(getApiPath("auth/renew"), { method: "POST" });
  } catch (err) {
    notify.showError((err instanceof Error && err.message) || "Failed to renew token");
    throw err;
  }
}

// GET /api/auth/token/list
export async function getApiKeys(): Promise<ApiToken[]> {
  try {
    return await fetchJSON<ApiToken[]>(getApiPath("auth/token/list"));
  } catch (err) {
    // 404 means there are no tokens yet, so don't show an error for it
    if (!(err instanceof HttpError && err.status === 404)) {
      notify.showError((err instanceof Error && err.message) || "Failed to get API tokens");
    }
    throw err;
  }
}

// POST /api/auth/token
export async function createApiKey(params: CreateApiTokenParams): Promise<void> {
  try {
    await fetchURL(getApiPath("auth/token", params), { method: "POST" });
  } catch (err) {
    notify.showError((err instanceof Error && err.message) || "Failed to create API token");
    throw err;
  }
}

// DELETE /api/auth/token
export async function deleteApiKey(params: DeleteApiTokenParams): Promise<void> {
  try {
    await fetchURL(getApiPath("auth/token", params), { method: "DELETE" });
  } catch (err) {
    notify.showError((err instanceof Error && err.message) || "Failed to delete API token");
    throw err;
  }
}

function arrayBufferToBase64(buffer: ArrayBuffer): string {
  let binary = "";
  for (const byte of new Uint8Array(buffer)) {
    binary += String.fromCharCode(byte);
  }
  return btoa(binary).replace(/=/g, "").replace(/\+/g, "-").replace(/\//g, "_");
}

function base64ToArrayBuffer(base64url: string): ArrayBuffer {
  // Convert URL-safe base64 to standard base64
  let base64 = base64url.replace(/-/g, "+").replace(/_/g, "/");
  while (base64.length % 4) {
    base64 += "=";
  }
  return Uint8Array.from(atob(base64), (c) => c.charCodeAt(0)).buffer;
}

function decodeDescriptor(descriptor: PasskeyDescriptorJSON): PublicKeyCredentialDescriptor {
  return { ...descriptor, id: base64ToArrayBuffer(descriptor.id) };
}

function decodeRequestOptions(options: PasskeyRequestOptionsJSON): PublicKeyCredentialRequestOptions {
  const { challenge, allowCredentials, ...rest } = options;
  return {
    ...rest,
    challenge: base64ToArrayBuffer(challenge),
    ...(allowCredentials ? { allowCredentials: allowCredentials.map(decodeDescriptor) } : {}),
  };
}

function decodeCreationOptions(options: PasskeyCreationOptionsJSON): PublicKeyCredentialCreationOptions {
  const { challenge, user, excludeCredentials, ...rest } = options;
  return {
    ...rest,
    challenge: base64ToArrayBuffer(challenge),
    user: { ...user, id: base64ToArrayBuffer(user.id) },
    ...(excludeCredentials ? { excludeCredentials: excludeCredentials.map(decodeDescriptor) } : {}),
  };
}

function formatCredentialResponse(cred: PublicKeyCredential) {
  const response = cred.response as AuthenticatorAssertionResponse;
  return {
    id: cred.id,
    rawId: arrayBufferToBase64(cred.rawId),
    type: cred.type,
    response: {
      clientDataJSON: arrayBufferToBase64(response.clientDataJSON),
      authenticatorData: arrayBufferToBase64(response.authenticatorData),
      signature: arrayBufferToBase64(response.signature),
      userHandle: response.userHandle ? arrayBufferToBase64(response.userHandle) : null,
    },
  };
}

function formatAttestationResponse(cred: PublicKeyCredential) {
  const response = cred.response as AuthenticatorAttestationResponse;
  return {
    id: cred.id,
    rawId: arrayBufferToBase64(cred.rawId),
    type: cred.type,
    response: {
      clientDataJSON: arrayBufferToBase64(response.clientDataJSON),
      attestationObject: arrayBufferToBase64(response.attestationObject),
      transports: response.getTransports ? response.getTransports() : [],
    },
  };
}

export async function beginPasskeyLogin(username: string, password: string): Promise<void> {
  const res = await fetch(getApiPath("auth/webauthn/begin-login", { username }), {
    method: "POST",
    credentials: "same-origin",
    headers: {
      "X-Password": encodeURIComponent(password),
    },
  });
  if (res.status !== 200) {
    throw new Error(await readJsonError(res, "Passkey login failed"));
  }
  const body = (await res.json()) as PasskeyBeginResponse<PasskeyRequestOptionsJSON>;

  const credential = (await navigator.credentials.get({
    publicKey: decodeRequestOptions(body.publicKey),
  })) as PublicKeyCredential | null;
  if (!credential) {
    throw new Error("Passkey login failed");
  }

  const finishPath = getApiPath("auth/webauthn/finish-login", { session_id: body.sessionID });
  const finishRes = await fetch(finishPath, {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(formatCredentialResponse(credential)),
  });
  if (finishRes.status !== 200) {
    throw new Error(await readJsonError(finishRes, "Passkey login failed"));
  }
}

function actorPasswordHeaders(actorPassword?: string): Record<string, string> {
  if (actorPassword === undefined) {
    return {};
  }
  return { "X-Password": encodeURIComponent(actorPassword) };
}

function isActorPasswordRequired(err: HttpError): boolean {
  return (
    err.status === 401 &&
    (err.message.includes("X-Password") ||
      err.message.includes("password is required") ||
      err.message.includes("invalid password"))
  );
}

export function isPasskeyActorPasswordCancelled(err: Error | null | undefined): boolean {
  return err?.name === passkeyCancelledName;
}

function promptActorPassword(): Promise<string> {
  return new Promise((resolve, reject) => {
    mutations.showPrompt({
      name: "password",
      cancel: () => {
        const err = new Error("Password confirmation cancelled");
        err.name = passkeyCancelledName;
        reject(err);
      },
      props: {
        infoText: i18n.global.t("prompts.confirmPasswordToSaveUser"),
        submitLabel: i18n.global.t("general.confirm"),
        submitCallback: async (actorPassword: string) => {
          resolve(actorPassword);
        },
      },
    });
  });
}

// Password logins: send without X-Password first; if the server asks for it, prompt and retry once.
async function withPasskeyActorPassword(
  options: PasskeyActorOptions,
  send: (actorPassword?: string) => Promise<void>,
): Promise<void> {
  if (options.actorPassword !== undefined) {
    await send(options.actorPassword);
    return;
  }
  try {
    await send();
  } catch (err) {
    const canRetry =
      state.user?.loginMethod === "password" &&
      options.skipActorPasswordConfirm !== true &&
      err instanceof HttpError &&
      isActorPasswordRequired(err);
    if (!canRetry) {
      throw err;
    }
    await send(await promptActorPassword());
  }
}

async function registerPasskey(actorPassword?: string): Promise<void> {
  const passwordHeaders = actorPasswordHeaders(actorPassword);
  const res = await fetch(getApiPath("auth/webauthn/begin-register"), {
    method: "POST",
    credentials: "same-origin",
    headers: passwordHeaders,
  });
  if (res.status !== 200) {
    throw new HttpError(await readJsonError(res, "Failed to begin passkey registration"), res.status);
  }
  const body = (await res.json()) as PasskeyBeginResponse<PasskeyCreationOptionsJSON>;
  const credential = (await navigator.credentials.create({
    publicKey: decodeCreationOptions(body.publicKey),
  })) as PublicKeyCredential | null;
  if (!credential) {
    throw new Error("Failed to register passkey");
  }
  const formatted = formatAttestationResponse(credential);
  const name = prompt('Name for this passkey (e.g. "iPhone", "YubiKey"):') || "Passkey";
  const finishPath = getApiPath("auth/webauthn/finish-register", { session_id: body.sessionID, name });
  const finishRes = await fetch(finishPath, {
    method: "POST",
    credentials: "same-origin",
    headers: {
      "Content-Type": "application/json",
      ...passwordHeaders,
    },
    body: JSON.stringify(formatted),
  });
  if (finishRes.status !== 200) {
    throw new HttpError(await readJsonError(finishRes, "Failed to register passkey"), finishRes.status);
  }
}

export function beginPasskeyRegistration(options: PasskeyActorOptions = {}): Promise<void> {
  return withPasskeyActorPassword(options, registerPasskey);
}

// DELETE /api/auth/webauthn/{id}
export function deletePasskeyCredential(
  credentialId: string,
  options: PasskeyActorOptions = {},
): Promise<void> {
  return withPasskeyActorPassword(options, async (actorPassword) => {
    const res = await fetch(getApiPath(`auth/webauthn/${encodeURIComponent(credentialId)}`), {
      method: "DELETE",
      credentials: "same-origin",
      headers: actorPasswordHeaders(actorPassword),
    });
    if (res.status !== 200) {
      throw new HttpError(await readJsonError(res, "Failed to delete passkey"), res.status);
    }
  });
}
