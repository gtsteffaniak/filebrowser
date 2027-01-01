import type { Permissions } from "./users.ts";

/** Entry of GET /api/auth/token/list */
export interface ApiToken {
  token: string;
  name: string;
  issuedAt: number;
  expiresAt: number;
  minimal: boolean;
  revoked: boolean;
  /** The backend capitalizes this key */
  Permissions?: Permissions;
}

/** Query parameters of POST /api/auth/token */
export type CreateApiTokenParams = {
  name: string;
  days: number;
  /** Comma separated permission names, or "minimal" */
  permissions?: string;
  minimal?: boolean;
};

export type DeleteApiTokenParams = {
  name: string;
};

export interface GenerateOtpResponse {
  message: string;
  /** otpauth:// URL for the QR code */
  url: string;
}

export interface AuthErrorBody {
  message?: string;
}

export interface PasskeyActorOptions {
  actorPassword?: string;
  skipActorPasswordConfirm?: boolean;
}

/** WebAuthn credential descriptor as sent by the server, with a base64url id */
export type PasskeyDescriptorJSON = Omit<PublicKeyCredentialDescriptor, "id"> & {
  id: string;
};

export type PasskeyRequestOptionsJSON = Omit<
  PublicKeyCredentialRequestOptions,
  "challenge" | "allowCredentials"
> & {
  challenge: string;
  allowCredentials?: PasskeyDescriptorJSON[];
};

export type PasskeyCreationOptionsJSON = Omit<
  PublicKeyCredentialCreationOptions,
  "challenge" | "user" | "excludeCredentials"
> & {
  challenge: string;
  user: Omit<PublicKeyCredentialUserEntity, "id"> & { id: string };
  excludeCredentials?: PasskeyDescriptorJSON[];
};

export interface PasskeyBeginResponse<T> {
  sessionID: string;
  publicKey: T;
}
