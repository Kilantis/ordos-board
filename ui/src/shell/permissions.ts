import { session } from "../api/api";
import { operationPermissions } from "../api/operations";
import type { OperationId } from "../api/operations";
import { useApiQuery } from "./queries";

/**
 * Check the permissions for every requested operation once the session loads.
 * The server enforces permissions independently on each request.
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

/** Navigation and direct links share the route's access rule. A page with
 * multiple sections can choose the rule based on its search parameters. */
export interface RouteAccess {
  access?:
    PageAccess | ((search: Record<string, unknown>) => PageAccess | undefined);
}

declare module "@tanstack/react-router" {
  interface StaticDataRouteOption extends RouteAccess {}
}

/** Routes without an access rule are open to every signed-in user. */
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
