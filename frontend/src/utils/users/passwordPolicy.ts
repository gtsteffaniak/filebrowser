import { globalVars } from "@/utils/config/constants.ts";

const DEFAULT_PASSWORD_MIN_LENGTH = 5;

export interface PasswordPolicyResult {
  minLength: number;
  minLengthMet: boolean;
  passwordsMatch: boolean;
  valid: boolean;
  showMismatch: boolean;
  showLengthHint: boolean;
}

export function passwordMinLength(): number {
  const n = Number(globalVars.passwordMinLength);
  if (!Number.isFinite(n) || n < 1) {
    return DEFAULT_PASSWORD_MIN_LENGTH;
  }
  return n;
}

export function evaluatePasswordPolicy(
  password: string | null | undefined,
  confirmPassword: string | null | undefined,
): PasswordPolicyResult {
  const a = password ?? "";
  const b = confirmPassword ?? "";
  const min = passwordMinLength();
  const minLengthMet = a.length >= min;
  const passwordsMatch = a.length > 0 && b.length > 0 && a === b;
  const valid = minLengthMet && passwordsMatch;
  return {
    minLength: min,
    minLengthMet,
    passwordsMatch,
    valid,
    showMismatch: b.length > 0 && a !== b,
    showLengthHint: a.length > 0,
  };
}
