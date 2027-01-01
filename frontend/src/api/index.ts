// Backend route organization:
// - /api/users/ -> users.js
// - /api/auth/ -> auth.js
// - /api/resources/ -> resources.js
// - /api/access/ -> access.js
// - /api/share/ (and /api/shares/) -> share.ts
// - /api/settings/ -> settings.ts
// - /api/tools/ -> tools.js
// - /api/office/ -> office.ts
// - /api/wopi/ -> wopi.ts
// - /api/media/ -> media.ts
// - /public/api/* -> public functions in respective files (e.g., resourcesApi.fetchFilesPublic)

import * as accessApi from "./access.js";
import * as authApi from "./auth.js";
import * as mediaApi from "./media.ts";
import * as officeApi from "./office.ts";
import * as resourcesApi from "./resources.js";
import * as settingsApi from "./settings.ts";
import * as shareApi from "./share.ts";
import * as toolsApi from "./tools.js";
import * as usersApi from "./users.js";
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
