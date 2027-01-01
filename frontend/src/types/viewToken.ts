/** from POST /api/resources/view-token */
export interface ViewToken {
  viewToken: string;
  /** Unix seconds */
  expiresAt: number;
}

export interface ViewRequest {
  source?: string;
  path?: string;
  viewToken?: string;
}
