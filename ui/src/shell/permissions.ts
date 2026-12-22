import { session } from "../api/api";
import { operationPermissions } from "../api/operations";
import type { OperationId } from "../api/operations";
import { useApiQuery } from "./queries";

/**
 * Whether the signed-in caller may call every given API operation, from the
 * permission the contract declares for each. Undefined until the session is
 * read. Pages, controls and fields name the operations they call; the server
 * still checks every request.
 */
export function useAllowed() {
  const answer = useApiQuery(["session"], session).data;
  return (...operations: OperationId[]): boolean | undefined => {
    if (answer === undefined) return undefined;
    if (!answer.ok) return false;
    const held = answer.value.permissions;
    return operations.every((operation) => {
      const permission = operationPermissions[operation];
      return permission === null || held.includes(permission);
    });
  };
}

/** What opening a page requires: one operation, all of a set, or any of a set. */
export type PageAccess =
  OperationId | { anyOf: OperationId[] } | { allOf: OperationId[] };

/**
 * A route's access, declared once on the route: the navigation offers the
 * page and the page opens only when it is allowed. A route whose sections are
 * chosen by search parameters declares it from them.
 */
export interface RouteAccess {
  access?:
    PageAccess | ((search: Record<string, unknown>) => PageAccess | undefined);
}

declare module "@tanstack/react-router" {
  interface StaticDataRouteOption extends RouteAccess {}
}

/** Whether a page may open; true when it declares no access. */
export function pageAllowed(
  can: ReturnType<typeof useAllowed>,
  declared: RouteAccess["access"],
  search: Record<string, unknown>,
): boolean | undefined {
  const access = typeof declared === "function" ? declared(search) : declared;
  if (access === undefined) return true;
  if (typeof access === "string") return can(access);
  if ("allOf" in access) return can(...access.allOf);
  const answers = access.anyOf.map((operation) => can(operation));
  if (answers.includes(true)) return true;
  return answers.includes(undefined) ? undefined : false;
}
