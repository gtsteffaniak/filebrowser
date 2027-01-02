import type {
  AccessMessage,
  AccessRule,
  AccessRuleEntry,
  AccessSourceCatalog,
  GroupList,
  GroupListWithMembers,
  SourceBindingBody,
  SourceBindings,
  SourceHome,
  SourceHomePatch,
} from "@/types/access.ts";
import { getApiPath, type QueryParams } from "@/utils/files/url.ts";
import { fetchJSON } from "./utils.ts";

const sourcePath = (source: string, resource: "bindings" | "home", params: QueryParams = {}) =>
  getApiPath(`access/sources/${encodeURIComponent(source)}/${resource}`, params);

export function getAccessRule(source: string, path: string): Promise<AccessRule> {
  return fetchJSON<AccessRule>(getApiPath("access", { source, path }));
}

/** All rules of a source, keyed by path */
export function getAllAccessRules(source: string): Promise<Record<string, AccessRule>> {
  return fetchJSON<Record<string, AccessRule>>(getApiPath("access", { source }));
}

export function addAccessRule(source: string, path: string, body: AccessRuleEntry): Promise<AccessMessage> {
  return fetchJSON<AccessMessage>(getApiPath("access", { source, path }), {
    method: "POST",
    body: JSON.stringify(body),
  });
}

export function deleteAccessRule(source: string, path: string, entry: AccessRuleEntry): Promise<AccessMessage> {
  const { allow, ruleCategory, value, cascade } = entry;
  const params: QueryParams = { source, path, ruleType: allow ? "allow" : "deny", ruleCategory, value };
  if (cascade) {
    params.cascade = true;
  }
  return fetchJSON<AccessMessage>(getApiPath("access", params), { method: "DELETE" });
}

export function updateAccessPath(source: string, oldPath: string, newPath: string): Promise<AccessMessage> {
  return fetchJSON<AccessMessage>(getApiPath("access"), {
    method: "PATCH",
    body: JSON.stringify({ source, oldPath, newPath }),
  });
}

export function getGroups(): Promise<GroupList> {
  return fetchJSON<GroupList>(getApiPath("access/groups"));
}

export function getUserGroups(username: string): Promise<GroupList> {
  return fetchJSON<GroupList>(getApiPath("access/groups", { user: username }));
}

export function getGroupsWithMembers(): Promise<GroupListWithMembers> {
  return fetchJSON<GroupListWithMembers>(getApiPath("access/groups", { members: "true" }));
}

/** Creates or replaces a group's members; with `create`, an existing group returns 409 */
export function saveGroup(group: string, members: string[], create = false): Promise<AccessMessage> {
  return fetchJSON<AccessMessage>(getApiPath("access/group"), {
    method: "PUT",
    body: JSON.stringify({ group, members, create }),
  });
}

/** Replaces a user's group memberships; all groups must exist */
export function saveUserGroups(username: string, groups: string[]): Promise<AccessMessage> {
  return fetchJSON<AccessMessage>(getApiPath("access/user-groups"), {
    method: "PUT",
    body: JSON.stringify({ user: username, groups }),
  });
}

/** Also removes the group from every access rule */
export function deleteGroup(group: string): Promise<AccessMessage> {
  return fetchJSON<AccessMessage>(getApiPath("access/group", { group }), { method: "DELETE" });
}

/** Every configured source, including those the admin cannot browse */
export function getSources(): Promise<AccessSourceCatalog> {
  return fetchJSON<AccessSourceCatalog>(getApiPath("access/sources"));
}

export function getSourceBindings(source: string): Promise<SourceBindings> {
  return fetchJSON<SourceBindings>(sourcePath(source, "bindings"));
}

export function putSourceBinding(source: string, body: SourceBindingBody): Promise<SourceBindings> {
  return fetchJSON<SourceBindings>(sourcePath(source, "bindings"), {
    method: "PUT",
    body: JSON.stringify(body),
  });
}

export function deleteSourceBinding(source: string, group: string, id?: string): Promise<AccessMessage> {
  const params: QueryParams = id ? { id } : { group };
  return fetchJSON<AccessMessage>(sourcePath(source, "bindings", params), { method: "DELETE" });
}

export function getSourceHome(source: string): Promise<SourceHome> {
  return fetchJSON<SourceHome>(sourcePath(source, "home"));
}

export function patchSourceHome(source: string, body: SourceHomePatch): Promise<SourceHome> {
  return fetchJSON<SourceHome>(sourcePath(source, "home"), {
    method: "PATCH",
    body: JSON.stringify(body),
  });
}
