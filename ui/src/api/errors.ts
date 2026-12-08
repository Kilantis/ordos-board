import type { ApiError } from "./api";

const messages: Record<string, (args: Record<string, string>) => string> = {
  NOT_FOUND: (args) => {
    if (args.intent !== undefined)
      return `Intent ${args.intent} was not found.`;
    if (args.proof !== undefined)
      return `No proof is available for ${args.proof}.`;
    return "The requested item was not found.";
  },
  UNREACHABLE: () => "Could not reach the server. Please try again.",
  FORBIDDEN: () => "Access denied. Check your sign-in details.",
  INSUFFICIENT_PERMISSION: () =>
    "You do not have permission for this operation.",
  INVALID_ARGUMENT: () =>
    "Some values are invalid. Check the form and try again.",
  CONFLICT: () =>
    "The data has changed or this operation is no longer allowed.",
  RATE_LIMITED: () => "Too many requests. Please try again shortly.",
  INTERNAL: () => "Something went wrong. Please try again.",
};

/** Keep backend diagnostics out of user-facing messages, including unknown codes. */
export function errorMessage(error: ApiError): string {
  return Object.hasOwn(messages, error.code)
    ? messages[error.code](error.args ?? {})
    : "The request failed. Please try again.";
}
