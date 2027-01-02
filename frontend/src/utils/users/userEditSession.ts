import { reactive } from "vue";
import type { JsonValue } from "@/types/settings.ts";
import type { UserObject, UserScope } from "@/types/users.ts";

export interface UserEditDraft {
  targetUsername: string | null;
  user: Partial<UserObject> | null;
  profileUser: Partial<UserObject> | null;
  selectedSources: UserScope[];
  originalSnapshot: Record<string, JsonValue> | null;
}

type UserEditListener = (session: UserEditSession) => void;

export interface UserEditSession extends UserEditDraft {
  listeners: Set<UserEditListener>;
}

let activeSession: UserEditSession | null = null;

export function createUserEditSession(payload: Partial<UserEditDraft> = {}): UserEditSession {
  activeSession = reactive<UserEditSession>({
    targetUsername: payload.targetUsername ?? null,
    user: payload.user ?? null,
    profileUser: payload.profileUser ?? null,
    selectedSources: payload.selectedSources ?? [],
    originalSnapshot: payload.originalSnapshot ?? null,
    listeners: new Set<UserEditListener>(),
  });
  return activeSession;
}

export function getUserEditSession(): UserEditSession | null {
  return activeSession;
}

export function destroyUserEditSession(): void {
  activeSession = null;
}

export function updateUserEditSession(patch: Partial<UserEditDraft>): void {
  if (!activeSession) {
    return;
  }
  Object.assign(activeSession, patch);
  for (const listener of activeSession.listeners) {
    listener(activeSession);
  }
}

export function subscribeUserEditSession(listener: UserEditListener): () => void {
  if (!activeSession) {
    return () => {};
  }
  activeSession.listeners.add(listener);
  return () => {
    activeSession?.listeners.delete(listener);
  };
}

/** A JSON deep copy, which also drops reactivity */
export function cloneUserEditSessionValue<T>(value: T): T {
  return JSON.parse(JSON.stringify(value ?? null)) as T;
}
