export type AccessRuleCategory = "user" | "group" | "all";

/** from backend access.FrontendRuleSet */
export interface AccessRuleSet {
  users: string[];
  groups: string[];
}

/** from backend access.FrontendAccessRule */
export interface AccessRule {
  denyAll?: boolean;
  deny: AccessRuleSet;
  allow: AccessRuleSet;
  sourceDenyDefault: boolean;
  pathExists: boolean;
}

/** from backend access.FileActions */
export interface FileActions {
  read: boolean;
  download: boolean;
  create: boolean;
  modify: boolean;
  delete: boolean;
}

export interface AccessRuleEntry {
  allow: boolean;
  ruleCategory: AccessRuleCategory;
  value: string;
  cascade?: boolean;
}

export interface AccessMessage {
  message: string;
  /** cascade deletes only */
  count?: number;
  /** group saves only */
  unknownMembers?: string[];
}

export interface GroupList {
  groups: string[];
}

export interface GroupListWithMembers extends GroupList {
  members?: Record<string, string[]>;
}

/** from backend state.AccessSourceCatalogEntry */
export interface AccessSource {
  name: string;
  path: string;
  bindingCount: number;
  canBrowse: boolean;
  defaultUserScope: string;
  createUserDir: boolean;
  defaultEnabled: boolean;
  defaultPermissions?: FileActions;
}

export interface AccessSourceCatalog {
  sources: AccessSource[] | null;
  unboundSourceCount: number;
}

/** from backend state.AccessBindingView */
export interface AccessBinding {
  id: string;
  group: string;
  groupId: string;
  origin: string;
  root: string;
  actions: FileActions;
  lockedFromConfig: boolean;
  lockMessage?: string;
}

export interface SourceBindings {
  source: string;
  bindings: AccessBinding[] | null;
}

export interface SourceBindingBody {
  id?: string;
  group: string;
  groupId?: string;
  root?: string;
  actions: FileActions;
  members?: string[];
}

/** from backend state.SourceHomeSettings */
export interface SourceHome {
  source: string;
  defaultUserScope: string;
  createUserDir: boolean;
  exampleHome?: string;
}

export type SourceHomePatch = Partial<Pick<SourceHome, "defaultUserScope" | "createUserDir">>;
