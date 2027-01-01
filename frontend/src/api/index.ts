// Backend route organization:
// - /api/users/ -> users.ts
// - /api/auth/ -> auth.ts
// - /api/resources/ -> resources.js
// - /api/access/ -> access.ts
// - /api/share/ (and /api/shares/) -> share.ts
// - /api/settings/ -> settings.ts
// - /api/tools/ -> tools.ts
// - /api/office/ -> office.ts
// - /api/wopi/ -> wopi.ts
// - /api/media/ -> media.ts
// - /public/api/* -> public functions in respective files (e.g., resourcesApi.fetchFilesPublic)

import * as accessApi from "./access.ts";
import * as authApi from "./auth.ts";
import * as mediaApi from "./media.ts";
import * as officeApi from "./office.ts";
import * as resourcesApi from "./resources.js";
import * as settingsApi from "./settings.ts";
import * as shareApi from "./share.ts";
import * as toolsApi from "./tools.ts";
import * as usersApi from "./users.ts";
import * as wopiApi from "./wopi.ts";
import * as quotasApi from "./quotas.ts";

export {
    accessApi,
    authApi,
    mediaApi,
    officeApi,
    quotasApi,
    resourcesApi,
    settingsApi,
    shareApi,
    toolsApi,
    usersApi,
    wopiApi,
};
