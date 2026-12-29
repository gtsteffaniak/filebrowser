import { getters, state } from "@/store/index.ts";
import { tools } from "@/utils/config/constants.ts";
import { getObjectProperty } from "@/utils/browser/object.ts";
import type { ToolAccessDefaults } from "@/types/settings.ts";
import type { UserObject } from "@/types/users.ts";

type ToolPolicyItem = NonNullable<ToolAccessDefaults["items"]>[number];
type ToolAccessMap = Record<string, boolean>;

interface ToolAccessContext {
  user?: Pick<UserObject, "toolAccess"> | null;
  policyItems?: ToolPolicyItem[];
  isAdmin?: boolean;
}

export function toolIdFromPath(path: string): string | null {
  const tool = tools().find((entry) => entry.path === path);
  return tool?.id || null;
}

function policyItemFor(toolId: string, policyItems: ToolPolicyItem[] | undefined): ToolPolicyItem | undefined {
  return policyItems?.find((entry) => entry.toolId === toolId);
}

export function resolveHasToolAccess(
  toolId: string,
  {
    user = state.user,
    policyItems = state.toolAccessDefaultsPolicy?.items,
    isAdmin = getters.isAdmin(),
  }: ToolAccessContext = {},
): boolean {
  if (!toolId) {
    return false;
  }
  if (isAdmin) {
    return true;
  }
  const policyItem = policyItemFor(toolId, policyItems);
  if (policyItem?.enforced) {
    return !!policyItem.enabled;
  }
  const userValue = getObjectProperty(user?.toolAccess, toolId);
  if (typeof userValue === "boolean") {
    return userValue;
  }
  if (policyItem) {
    return !!policyItem.enabled;
  }
  return true;
}

export function hasToolAccess(toolId: string): boolean {
  return resolveHasToolAccess(toolId);
}

export function availableTools() {
  return tools().filter((tool) => hasToolAccess(tool.id));
}

export function normalizeUserToolAccess(
  toolAccess: ToolAccessMap | null | undefined = {},
  policyItems: ToolPolicyItem[] = [],
): ToolAccessMap {
  const normalized: ToolAccessMap = {};
  for (const tool of tools()) {
    const policyItem = policyItemFor(tool.id, policyItems);
    if (policyItem?.enforced) {
      normalized[tool.id] = !!policyItem.enabled;
      continue;
    }
    const userValue = getObjectProperty(toolAccess, tool.id);
    if (typeof userValue === "boolean") {
      normalized[tool.id] = userValue;
      continue;
    }
    normalized[tool.id] = policyItem ? !!policyItem.enabled : true;
  }
  return normalized;
}
